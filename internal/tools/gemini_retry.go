package tools

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"
)

// GeminiRetryPolicy configures per-attempt timeout and exponential backoff for StreamGenerate.
type GeminiRetryPolicy struct {
	MaxAttempts    int
	AttemptTimeout time.Duration
	BaseBackoff    time.Duration
	MaxBackoff     time.Duration
	RateLimitCool  time.Duration
}

// DefaultGeminiRetryPolicy returns safe defaults for StreamGenerate calls.
func DefaultGeminiRetryPolicy() GeminiRetryPolicy {
	return GeminiRetryPolicy{
		MaxAttempts:    3,
		AttemptTimeout: 30 * time.Second,
		BaseBackoff:    500 * time.Millisecond,
		MaxBackoff:     5 * time.Second,
		RateLimitCool:  5 * time.Minute,
	}
}

// HTTPStatusError carries an HTTP status code for retry/cooldown classification.
type HTTPStatusError struct {
	StatusCode int
	Msg        string
}

func (e *HTTPStatusError) Error() string {
	if e.Msg != "" {
		return fmt.Sprintf("HTTP %d: %s", e.StatusCode, e.Msg)
	}
	return fmt.Sprintf("HTTP %d", e.StatusCode)
}

func isRetryableStatus(code int) bool {
	return code == http.StatusTooManyRequests || code == http.StatusBadGateway ||
		code == http.StatusServiceUnavailable || code == http.StatusGatewayTimeout
}

// DoWithGeminiRetry executes fn with bounded attempts, per-attempt timeout, backoff,
// and automatic 429 cooldown signaling to pool (when non-nil).
func DoWithGeminiRetry[T any](
	ctx context.Context,
	policy GeminiRetryPolicy,
	pool *AccountPool,
	endpointID string,
	fn func(ctx context.Context) (T, error),
) (T, error) {
	var zero T
	if policy.MaxAttempts <= 0 {
		policy.MaxAttempts = 1
	}
	if policy.BaseBackoff <= 0 {
		policy.BaseBackoff = 100 * time.Millisecond
	}
	if policy.MaxBackoff <= 0 {
		policy.MaxBackoff = 5 * time.Second
	}
	if policy.RateLimitCool <= 0 {
		policy.RateLimitCool = 5 * time.Minute
	}

	var lastErr error
	backoff := policy.BaseBackoff
	for attempt := 1; attempt <= policy.MaxAttempts; attempt++ {
		actx := ctx
		var cancel context.CancelFunc
		if policy.AttemptTimeout > 0 {
			actx, cancel = context.WithTimeout(ctx, policy.AttemptTimeout)
		}
		res, err := fn(actx)
		if cancel != nil {
			cancel()
		}
		if err == nil {
			if pool != nil && endpointID != "" {
				pool.ReportSuccess(endpointID, time.Now().UTC())
			}
			return res, nil
		}
		lastErr = err

		var statusErr *HTTPStatusError
		if errors.As(err, &statusErr) {
			if statusErr.StatusCode == http.StatusTooManyRequests && pool != nil && endpointID != "" {
				pool.ReportFailure(endpointID, policy.RateLimitCool, err.Error(), time.Now().UTC())
			}
			if !isRetryableStatus(statusErr.StatusCode) {
				return zero, err
			}
		}

		if attempt == policy.MaxAttempts {
			break
		}
		select {
		case <-ctx.Done():
			return zero, ctx.Err()
		case <-time.After(backoff):
		}
		backoff *= 2
		if backoff > policy.MaxBackoff {
			backoff = policy.MaxBackoff
		}
	}
	return zero, lastErr
}
