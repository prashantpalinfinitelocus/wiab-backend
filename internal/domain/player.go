package domain

// Player is who is playing a run: a logged-in user, or a visitor on a guest pass whose ID is a throwaway id.
type Player struct {
	ID    string
	Guest bool
}
