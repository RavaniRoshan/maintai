package knowledge

import (
	"context"
	"time"

	"github.com/RavaniRoshan/maintai/internal/core"
	"github.com/RavaniRoshan/maintai/internal/state"
	"github.com/google/uuid"
)

// Service manages scoped observations, approved Git knowledge, and skill trust verification (§26, B15).
type Service struct {
	store *state.Store
	clock core.Clock
}

// NewService constructs a knowledge Service backed by st.
func NewService(st *state.Store, clk core.Clock) *Service {
	if clk == nil {
		clk = core.RealClock{}
	}
	return &Service{store: st, clock: clk}
}

// ObservationInput describes a redacted local observation scoped by principal, repo, component, data class, and model destination.
type ObservationInput struct {
	RepoID    string
	Component string
	Principal string
	DataClass string
	ModelDest string
	Title     string
	Body      string
	SourceRef string
	TTL       time.Duration
}

// ObservationQuery selects authorized observations within an exact scope before size trimming (§26, T20).
type ObservationQuery struct {
	RepoID    string
	Component string
	Principal string
	DataClass string
	ModelDest string
	MaxBytes  int
}

// Observation represents a retrieved untrusted experience record with provenance and age metadata.
type Observation struct {
	MemoryID  string `json:"memoryId"`
	Title     string `json:"title"`
	Body      string `json:"body"`
	SourceRef string `json:"sourceRef"`
	Age       string `json:"age"`
	CreatedAt string `json:"createdAt"`
	Untrusted bool   `json:"untrusted"`
}

// RecordObservation redacts and persists a scoped observation (R20).
func (s *Service) RecordObservation(ctx context.Context, in ObservationInput) (state.MemoryRecord, error) {
	if s.store == nil {
		return state.MemoryRecord{}, core.InvalidInput("nil_store", "state store is required")
	}
	if in.RepoID == "" || in.Component == "" || in.Principal == "" || in.ModelDest == "" {
		return state.MemoryRecord{}, core.InvalidInput("incomplete_observation_scope", "repoId, component, principal, and modelDest are required")
	}
	dataClass := in.DataClass
	if dataClass == "" {
		dataClass = "internal"
	}
	ttl := in.TTL
	if ttl <= 0 {
		ttl = 30 * 24 * time.Hour
	}
	now := s.clock.Now().UTC()
	rec := state.MemoryRecord{
		MemoryID:  "obs_" + uuid.NewString()[:10],
		RepoID:    in.RepoID,
		Component: in.Component,
		Principal: in.Principal,
		DataClass: dataClass,
		ModelDest: in.ModelDest,
		Kind:      "observation",
		Title:     core.Redact(in.Title),
		Body:      core.Redact(in.Body),
		SourceRef: in.SourceRef,
		ExpiresAt: now.Add(ttl).Format(time.RFC3339Nano),
		CreatedAt: now.Format(time.RFC3339Nano),
	}
	if err := s.store.InsertMemory(ctx, rec); err != nil {
		return state.MemoryRecord{}, err
	}
	return rec, nil
}

// RetrieveObservations enforces scope isolation before retrieval and marks all returned items Untrusted=true (§26, T20).
func (s *Service) RetrieveObservations(ctx context.Context, q ObservationQuery) ([]Observation, error) {
	if s.store == nil {
		return nil, core.InvalidInput("nil_store", "state store is required")
	}
	dataClass := q.DataClass
	if dataClass == "" {
		dataClass = "internal"
	}
	recs, err := s.store.QueryMemories(ctx, q.RepoID, q.Component, q.Principal, dataClass, q.ModelDest, 50)
	if err != nil {
		return nil, err
	}

	now := s.clock.Now().UTC()
	maxBytes := q.MaxBytes
	if maxBytes <= 0 {
		maxBytes = 16 * 1024
	}
	usedBytes := 0
	var out []Observation
	for _, r := range recs {
		if r.ExpiresAt != "" {
			if exp, parseErr := time.Parse(time.RFC3339Nano, r.ExpiresAt); parseErr == nil && !exp.After(now) {
				continue
			}
		}
		age := "unknown"
		if created, parseErr := time.Parse(time.RFC3339Nano, r.CreatedAt); parseErr == nil {
			age = now.Sub(created).Round(time.Second).String()
		}
		entrySize := len(r.Title) + len(r.Body) + len(r.SourceRef)
		if usedBytes+entrySize > maxBytes && len(out) > 0 {
			break
		}
		usedBytes += entrySize
		out = append(out, Observation{
			MemoryID:  r.MemoryID,
			Title:     r.Title,
			Body:      r.Body,
			SourceRef: r.SourceRef,
			Age:       age,
			CreatedAt: r.CreatedAt,
			Untrusted: true,
		})
	}
	return out, nil
}
