package app

import (
	"context"
	"log/slog"
	"time"

	"github.com/Infinite-Locus-Product/wiab-be/internal/app/port"
	"github.com/Infinite-Locus-Product/wiab-be/internal/domain"
)

const seedBytes = 32

// GameService runs Fresh Tap on the server. The client only draws what a sync returns and reports taps; every
// score, life and rule decision happens here, inside a row lock on the run.
type GameService struct {
	store   port.Store
	captcha port.CaptchaVerifier
	secrets port.Secrets
	clock   port.Clock
	ids     port.IDGenerator
	rules   domain.GameRules
	// daySecret keys the day's card set, so it is the same for everyone that day but can't be worked out ahead.
	daySecret []byte
	cache     *scheduleCache
	music     domain.MusicCatalog // empty: the game plays its built-in bed
}

// GameOption configures optional parts of the GameService.
type GameOption func(*GameService)

// WithDaySecret sets the key the day's card set is derived from.
func WithDaySecret(secret []byte) GameOption { return func(s *GameService) { s.daySecret = secret } }

// WithMusic sets the backing-music catalog the day's sequence is picked from.
func WithMusic(c domain.MusicCatalog) GameOption { return func(s *GameService) { s.music = c } }

func NewGameService(store port.Store, captcha port.CaptchaVerifier, secrets port.Secrets, clock port.Clock,
	ids port.IDGenerator, rules domain.GameRules, opts ...GameOption) *GameService {
	s := &GameService{store: store, captcha: captcha, secrets: secrets, clock: clock, ids: ids, rules: rules,
		cache: newScheduleCache()}
	for _, o := range opts {
		o(s)
	}
	return s
}

// schedule rebuilds a run's cards and bubbles from its secret seed; every run deals its own set.
func (s *GameService) schedule(g *domain.GameSession) *domain.Schedule {
	return s.cache.get(g.ID, func() *domain.Schedule {
		return domain.BuildSchedule(g.Seed, domain.BuildCardSet(domain.RunCardSeed(g.Seed), s.rules), s.rules)
	})
}

// CardSet is the day's sample set, used only to lay out the day's music for the lobby.
func (s *GameService) CardSet(day string) *domain.CardSet {
	return s.cache.day(day, func() *domain.CardSet {
		return domain.BuildCardSet(domain.DaySeed(s.daySecret, day), s.rules)
	})
}

func (s *GameService) Rules() domain.GameRules { return s.rules }

// MusicFor is the soundtrack plan over a set of cards: the stored sequence of a run that has one, else the day's
// pick. A nil set means the day's sample set (the lobby, before a run has cards). Nil when no catalog is
// configured or the sequence is unknown.
func (s *GameService) MusicFor(day, sequenceID string, set *domain.CardSet) *domain.MusicPlan {
	seq, ok := s.music.Sequence(sequenceID)
	if !ok {
		if seq, ok = s.music.ForDay(day); !ok {
			return nil
		}
	}
	if set == nil {
		set = s.CardSet(day)
	}
	plan := s.music.Plan(seq, set)
	return &plan
}

// GameView is the state handed to the client after every call.
type GameView struct {
	Session   *domain.GameSession
	StartsIn  int
	ElapsedMs int
	Remaining int
	Card      *domain.Card     // the card showing or in play
	Cards     []domain.Card    // the whole set, sent when a run starts or is reloaded
	Schedule  *domain.Schedule // for the result screen
	Visible   []domain.Bubble
	Events    []domain.GameEvent
	Rejected  int
	Result    *GameResult // set once the run is over
	Music     *domain.MusicPlan
}

type GameResult struct {
	BestToday     int
	PointsAwarded int
	DailyRank     int
}

// Lobby is the pre-game screen's data.
type Lobby struct {
	BestToday   int
	RunsToday   int
	RunsPerDay  int
	ActiveRunID string
	Music       *domain.MusicPlan // today's soundtrack, so the first track can load on the start screen
}

func (s *GameService) Lobby(ctx context.Context, userID string) (*Lobby, error) {
	now := s.clock.Now()
	repos := s.store.Repos()
	best, err := repos.Games.BestScore(ctx, userID, domain.ISTDay(now))
	if err != nil {
		return nil, err
	}
	runs, err := repos.Games.CountStartedOn(ctx, userID, domain.ISTDay(now))
	if err != nil {
		return nil, err
	}
	today := domain.ISTDay(now)
	return &Lobby{BestToday: best, RunsToday: runs, RunsPerDay: s.rules.RunsPerDay, Music: s.MusicFor(today, "", nil)}, nil
}

// Start begins a run. Any run the player still has open is closed first, so one player plays one run at a time.
// A guest has no account to check; its runs are marked so they earn nothing and stay off the leaderboards.
func (s *GameService) Start(ctx context.Context, p domain.Player, captchaToken, remoteIP string) (*GameView, error) {
	userID := p.ID
	if err := s.captcha.Verify(ctx, captchaToken, port.CaptchaGameStart, remoteIP); err != nil {
		return nil, err
	}
	seed, err := s.secrets.Bytes(seedBytes)
	if err != nil {
		return nil, domain.Internal("could not seed the run", err)
	}
	var view *GameView
	err = s.store.Atomic(ctx, func(r port.Repositories) error {
		if !p.Guest {
			if err := s.ensurePlayable(ctx, r, userID); err != nil {
				return err
			}
		}
		now := s.clock.Now()
		if err := s.closeOpenRuns(ctx, r, userID, now); err != nil {
			return err
		}
		started, err := r.Games.CountStartedOn(ctx, userID, domain.ISTDay(now))
		if err != nil {
			return err
		}
		if started >= s.rules.RunsPerDay {
			return domain.RateLimited(domain.CodeGameDailyLimit, "you've played all your runs for today, come back tomorrow")
		}
		g := domain.NewGameSession(s.ids.NewID(), userID, seed, s.rules, now)
		g.Guest = p.Guest
		if seq, ok := s.music.ForRun(g.Seed); ok {
			g.MusicSequence = seq.ID // kept on the run for reporting (rules DS-4)
		}
		sched := s.schedule(g)
		visible := g.Reveal(sched, s.rules, now)
		if err := r.Games.Create(ctx, g); err != nil {
			return err
		}
		view = s.view(g, sched, now, visible, nil, 0)
		view.Cards = sched.Set.Cards
		return nil
	})
	return view, err
}

// ensurePlayable checks a logged-in player's account: active, with sign up done.
func (s *GameService) ensurePlayable(ctx context.Context, r port.Repositories, userID string) error {
	user, err := r.Users.GetByID(ctx, userID)
	if err != nil {
		return err
	}
	if err := user.EnsureActive(); err != nil {
		return err
	}
	return user.EnsureProfile()
}

func (s *GameService) closeOpenRuns(ctx context.Context, r port.Repositories, userID string, now time.Time) error {
	open, err := r.Games.OpenForUser(ctx, userID)
	if err != nil {
		return err
	}
	for _, g := range open {
		g.Finish(s.schedule(g), s.rules, now)
		if err := s.finalize(ctx, r, g, now); err != nil {
			return err
		}
	}
	return nil
}

// Sync is the game loop: accept taps, settle, reveal. Called every few hundred milliseconds while playing.
func (s *GameService) Sync(ctx context.Context, userID, gameID string, seq int, taps []domain.Tap) (*GameView, error) {
	return s.mutate(ctx, userID, gameID, func(g *domain.GameSession, sched *domain.Schedule, now time.Time) (domain.SyncResult, error) {
		return g.Sync(sched, s.rules, now, seq, taps)
	})
}

func (s *GameService) Pause(ctx context.Context, userID, gameID string) (*GameView, error) {
	return s.mutate(ctx, userID, gameID, func(g *domain.GameSession, _ *domain.Schedule, now time.Time) (domain.SyncResult, error) {
		return domain.SyncResult{}, g.Pause(s.rules, now)
	})
}

func (s *GameService) Resume(ctx context.Context, userID, gameID string) (*GameView, error) {
	return s.mutate(ctx, userID, gameID, func(g *domain.GameSession, _ *domain.Schedule, now time.Time) (domain.SyncResult, error) {
		return domain.SyncResult{}, g.Resume(s.rules, now)
	})
}

// Finish ends the run (EXIT, or the client saw the clock hit zero) and returns the result.
func (s *GameService) Finish(ctx context.Context, userID, gameID string) (*GameView, error) {
	return s.mutate(ctx, userID, gameID, func(g *domain.GameSession, sched *domain.Schedule, now time.Time) (domain.SyncResult, error) {
		return domain.SyncResult{Events: g.Finish(sched, s.rules, now)}, nil
	})
}

// Get returns a run's current state without changing it (for reloading the result screen).
func (s *GameService) Get(ctx context.Context, userID, gameID string) (*GameView, error) {
	v, err := s.mutate(ctx, userID, gameID, func(*domain.GameSession, *domain.Schedule, time.Time) (domain.SyncResult, error) {
		return domain.SyncResult{}, nil
	})
	if v != nil {
		v.Cards = v.Schedule.Set.Cards
	}
	return v, err
}

type mutation func(g *domain.GameSession, sched *domain.Schedule, now time.Time) (domain.SyncResult, error)

// mutate loads the run under a row lock, expires it if the client went quiet, applies fn, and finalises a run
// that has just ended (anomaly check and My wins points) in the same transaction.
func (s *GameService) mutate(ctx context.Context, userID, gameID string, fn mutation) (*GameView, error) {
	var view *GameView
	var fnErr error
	err := s.store.Atomic(ctx, func(r port.Repositories) error {
		g, err := r.Games.GetForUpdate(ctx, gameID, userID)
		if err != nil {
			return err
		}
		now := s.clock.Now()
		sched := s.schedule(g)
		wasOver := g.Status == domain.GameOver
		g.ExpireIfIdle(sched, s.rules, now)
		var res domain.SyncResult
		if g.Status != domain.GameOver || wasOver {
			res, fnErr = fn(g, sched, now)
		}
		if !wasOver && g.Status == domain.GameOver {
			if err := s.finalize(ctx, r, g, now); err != nil {
				return err
			}
		} else if err := r.Games.Save(ctx, g); err != nil {
			return err
		}
		if res.Visible == nil && g.Status != domain.GameOver {
			res.Visible = sched.Visible(g.ElapsedMs(now), g.RevealedMs)
		}
		view = s.view(g, sched, now, res.Visible, res.Events, len(res.Rejected))
		if g.Status == domain.GameOver {
			view.Result, err = s.result(ctx, r, g)
			return err
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	// A rejected sync (out of sequence, run over) still commits the idle check above; report the rule error after.
	if fnErr != nil {
		return view, fnErr
	}
	return view, nil
}

// finalize runs once when a run ends: flag machine-like play, then add My wins points within the daily cap.
func (s *GameService) finalize(ctx context.Context, r port.Repositories, g *domain.GameSession, now time.Time) error {
	g.Settle(s.rules)
	if g.Flagged {
		slog.WarnContext(ctx, "game run flagged", "game_id", g.ID, "reason", g.FlagReason, "score", g.Score)
	}
	if g.EarnsPoints(s.rules) {
		rewarded, err := r.Games.CountRewardedOn(ctx, g.UserID, g.Day)
		if err != nil {
			return err
		}
		if rewarded < s.rules.RewardedRunsPerDay {
			g.PointsAwarded = s.rules.RunPoints
			err = r.Points.Add(ctx, &domain.PointsEntry{
				ID: s.ids.NewID(), UserID: g.UserID, Points: g.PointsAwarded, Reason: domain.PointsForRun, RefID: g.ID,
				Day: g.Day, CreatedAt: now,
			})
			if err != nil {
				return err
			}
		}
	}
	return r.Games.Save(ctx, g)
}

func (s *GameService) result(ctx context.Context, r port.Repositories, g *domain.GameSession) (*GameResult, error) {
	best, err := r.Games.BestScore(ctx, g.UserID, g.Day)
	if err != nil {
		return nil, err
	}
	rank, _, err := r.Leaderboard.RankOf(ctx, domain.SingleDay(g.Day), g.UserID)
	if err != nil {
		return nil, err
	}
	return &GameResult{BestToday: best, PointsAwarded: g.PointsAwarded, DailyRank: rank}, nil
}

func (s *GameService) view(g *domain.GameSession, sched *domain.Schedule, now time.Time, visible []domain.Bubble,
	events []domain.GameEvent, rejected int) *GameView {
	elapsed := min(g.ElapsedMs(now), sched.Set.DurationMs)
	return &GameView{
		Session: g, StartsIn: g.StartsInMs(now), ElapsedMs: elapsed, Remaining: g.RemainingMs(sched, now),
		Card: sched.Set.CardAt(elapsed), Schedule: sched, Visible: visible, Events: events, Rejected: rejected,
		Music: s.MusicFor(g.Day, g.MusicSequence, sched.Set),
	}
}
