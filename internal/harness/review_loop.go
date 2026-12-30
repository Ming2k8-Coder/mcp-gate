package harness

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// ReviewStatus tracks the lifecycle of a dual-model generate+critic loop.
type ReviewStatus string

const (
	ReviewApproved  ReviewStatus = "approved"
	ReviewEscalated ReviewStatus = "escalated"
)

// CriticVerdict is returned by the restricted read-only critic model.
type CriticVerdict struct {
	Approved bool     `json:"approved"`
	Score    int      `json:"score"` // 0..100
	Feedback string   `json:"feedback,omitempty"`
	Issues   []string `json:"issues,omitempty"`
}

// ReviewRound captures one generate -> critique iteration.
type ReviewRound struct {
	Round    int           `json:"round"`
	Draft    string        `json:"draft"`
	Verdict  CriticVerdict `json:"verdict"`
	ReadOnly bool          `json:"readOnly"`
}

// ReviewLoopResult holds the final outcome and round history.
type ReviewLoopResult struct {
	Status     ReviewStatus  `json:"status"`
	FinalDraft string        `json:"finalDraft"`
	Rounds     []ReviewRound `json:"rounds"`
	MinScore   int           `json:"minScore"`
}

// GeneratorFunc produces a draft given the task prompt and prior critic feedback.
type GeneratorFunc func(ctx context.Context, prompt, feedback string, round int) (string, error)

// CriticFunc evaluates a draft in read-only mode.
type CriticFunc func(ctx context.Context, prompt, draft string, round int) (CriticVerdict, error)

// ReviewLoopConfig configures the dual-model review loop bounds.
type ReviewLoopConfig struct {
	MaxRounds int
	MinScore  int
}

// RunDualModelReview executes a fast generator paired with a read-only critic.
// It stops early once the critic approves and meets MinScore, otherwise feeds
// structured feedback into the next round until MaxRounds escalates the task.
func RunDualModelReview(ctx context.Context, prompt string, cfg ReviewLoopConfig, gen GeneratorFunc, critic CriticFunc) (ReviewLoopResult, error) {
	if gen == nil || critic == nil {
		return ReviewLoopResult{}, errors.New("both generator and critic functions are required")
	}
	if cfg.MaxRounds <= 0 {
		cfg.MaxRounds = 3
	}
	if cfg.MinScore <= 0 {
		cfg.MinScore = 80
	}

	var feedback string
	var rounds []ReviewRound
	var lastDraft string

	for r := 1; r <= cfg.MaxRounds; r++ {
		if err := ctx.Err(); err != nil {
			return ReviewLoopResult{}, err
		}
		draft, err := gen(ctx, prompt, feedback, r)
		if err != nil {
			return ReviewLoopResult{}, fmt.Errorf("generator round %d failed: %w", r, err)
		}
		lastDraft = draft

		verdict, err := critic(ctx, prompt, draft, r)
		if err != nil {
			return ReviewLoopResult{}, fmt.Errorf("critic round %d failed: %w", r, err)
		}
		rounds = append(rounds, ReviewRound{
			Round:    r,
			Draft:    draft,
			Verdict:  verdict,
			ReadOnly: true,
		})

		if verdict.Approved && verdict.Score >= cfg.MinScore {
			return ReviewLoopResult{
				Status:     ReviewApproved,
				FinalDraft: draft,
				Rounds:     rounds,
				MinScore:   cfg.MinScore,
			}, nil
		}

		feedback = formatCriticFeedback(verdict)
	}

	return ReviewLoopResult{
		Status:     ReviewEscalated,
		FinalDraft: lastDraft,
		Rounds:     rounds,
		MinScore:   cfg.MinScore,
	}, nil
}

func formatCriticFeedback(v CriticVerdict) string {
	var b strings.Builder
	if strings.TrimSpace(v.Feedback) != "" {
		b.WriteString(strings.TrimSpace(v.Feedback))
	}
	if len(v.Issues) > 0 {
		if b.Len() > 0 {
			b.WriteByte('\n')
		}
		for _, issue := range v.Issues {
			if t := strings.TrimSpace(issue); t != "" {
				fmt.Fprintf(&b, "- %s\n", t)
			}
		}
	}
	return strings.TrimSpace(b.String())
}
