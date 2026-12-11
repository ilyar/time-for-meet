package service

import "github.com/ever-guild/time_for_meet_bot/api"

// The wire types live in the public api package, aliases keep the rules below short
type (
	CreateInput      = api.CreateInput
	Mark             = api.Mark
	PatchInput       = api.PatchInput
	PatchResult      = api.PatchResult
	MyResponse       = api.MyResponse
	PollView         = api.PollView
	Summary          = api.Summary
	Candidate        = api.Candidate
	CandidatesResult = api.CandidatesResult
	FinalizeInput    = api.FinalizeInput
	FinalizeResult   = api.FinalizeResult
	Poll             = api.Poll
	Final            = api.Final
	Error            = api.Error
	MetaInput        = api.MetaInput
	Settings         = api.Settings
)

const (
	StateDraft      = api.StateDraft
	StateOpen       = api.StateOpen
	StateFinalized  = api.StateFinalized
	StateCancelled  = api.StateCancelled
	RevealOrganizer = api.RevealOrganizer
	RevealAfterVote = api.RevealAfterVote
	RevealOpen      = api.RevealOpen
)
