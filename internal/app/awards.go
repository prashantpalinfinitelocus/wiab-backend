package app

import (
	"context"
	"fmt"

	"github.com/Infinite-Locus-Product/wiab-be/internal/app/port"
	"github.com/Infinite-Locus-Product/wiab-be/internal/domain"
)

// ticketPrefix starts every e-ticket code (shown under the QR).
const ticketPrefix = "SPR-"

// AwardService runs Claim your reward: ops award a prize to a player, the player claims it with delivery details and
// a government ID inside the claim window, and gets an e-ticket.
type AwardService struct {
	store     port.Store
	files     port.FileStore
	clock     port.Clock
	ids       port.IDGenerator
	newTicket func() (string, error)
}

func NewAwardService(store port.Store, files port.FileStore, clock port.Clock, ids port.IDGenerator) *AwardService {
	return &AwardService{store: store, files: files, clock: clock, ids: ids, newTicket: func() (string, error) {
		code, err := domain.NewInviteCode()
		return ticketPrefix + code.String(), err
	}}
}

// Grant awards a prize to the player with the mobile (an ops action). The claim window opens now.
func (s *AwardService) Grant(ctx context.Context, rawMobile, kind, label string) (*domain.Award, error) {
	mobile, err := domain.ParseMobile(rawMobile)
	if err != nil {
		return nil, err
	}
	spec, err := domain.ParseRewardKind(kind)
	if err != nil {
		return nil, err
	}
	repos := s.store.Repos()
	u, err := repos.Users.FindByMobile(ctx, mobile)
	if err != nil {
		return nil, err
	}
	if u == nil {
		return nil, domain.NotFound("player")
	}
	a := domain.NewAward(s.ids.NewID(), u.ID, spec, label, s.clock.Now())
	if err := repos.Awards.Create(ctx, a); err != nil {
		return nil, err
	}
	return a, nil
}

// Awards is the player's prizes, newest first.
func (s *AwardService) Awards(ctx context.Context, userID string) ([]*domain.Award, error) {
	return s.store.Repos().Awards.ListByUser(ctx, userID)
}

// ClaimInput is a claim as the player sends it: the details plus the two ID photos.
type ClaimInput struct {
	Details         domain.ClaimDetails
	IDFront, IDBack []byte
}

// Claim validates the details and photos, stores the photos, and issues the ticket, all inside the claim window.
func (s *AwardService) Claim(ctx context.Context, userID, awardID string, in ClaimInput) (*domain.Award, error) {
	details, err := in.Details.Normalize()
	if err != nil {
		return nil, err
	}
	front, err := idImage(in.IDFront, "front")
	if err != nil {
		return nil, err
	}
	back, err := idImage(in.IDBack, "back")
	if err != nil {
		return nil, err
	}
	// Check the award before storing anything, so a closed or someone else's award never leaves files behind.
	award, err := s.find(ctx, userID, awardID)
	if err != nil {
		return nil, err
	}
	if err := award.EnsureClaimable(s.clock.Now()); err != nil {
		return nil, err
	}
	base := fmt.Sprintf("claims/%s/%s/", userID, awardID)
	details.IDFrontKey, details.IDBackKey = base+"id-front"+front.ext, base+"id-back"+back.ext
	for _, f := range []struct {
		key string
		img idPhoto
	}{{details.IDFrontKey, front}, {details.IDBackKey, back}} {
		if err := s.files.Put(ctx, f.key, f.img.data, f.img.mime); err != nil {
			return nil, domain.Internal("store the ID photo", err)
		}
	}
	ticket, err := s.newTicket()
	if err != nil {
		return nil, domain.Internal("draw a ticket code", err)
	}
	var out *domain.Award
	err = s.store.Atomic(ctx, func(r port.Repositories) error {
		a, err := r.Awards.GetForUpdate(ctx, awardID, userID)
		if err != nil {
			return err
		}
		if err := a.ApplyClaim(details, ticket, s.clock.Now()); err != nil {
			return err
		}
		out = a
		return r.Awards.Save(ctx, a)
	})
	return out, err
}

func (s *AwardService) find(ctx context.Context, userID, awardID string) (*domain.Award, error) {
	awards, err := s.store.Repos().Awards.ListByUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	for _, a := range awards {
		if a.ID == awardID {
			return a, nil
		}
	}
	return nil, domain.NotFound("reward")
}

// idPhotoMIME is the content type stored with each accepted ID photo type.
var idPhotoMIME = map[string]string{".jpg": "image/jpeg", ".png": "image/png", ".webp": "image/webp"}

type idPhoto struct {
	data      []byte
	mime, ext string
}

// idImage checks one ID photo by its bytes, not by what the client says it is.
func idImage(data []byte, side string) (idPhoto, error) {
	if len(data) == 0 {
		return idPhoto{}, domain.Validation(domain.CodeIDImageInvalid, "upload the "+side+" of your government ID")
	}
	if len(data) > domain.MaxIDImageBytes {
		return idPhoto{}, domain.Validation(domain.CodeIDImageInvalid, "each ID photo must be under 5 MB")
	}
	ext, ok := domain.IDImageExt(data)
	if !ok {
		return idPhoto{}, domain.Validation(domain.CodeIDImageInvalid, "the ID photo must be a JPG, PNG or WEBP image")
	}
	return idPhoto{data: data, mime: idPhotoMIME[ext], ext: ext}, nil
}
