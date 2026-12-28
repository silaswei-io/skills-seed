package agent

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestEffectiveParallelism(t *testing.T) {
	require.Equal(t, 2, EffectiveParallelism(2))
	require.Equal(t, 5, EffectiveParallelism(5))
	require.Equal(t, defaultAutoParallelism, EffectiveParallelism(0))
	require.Equal(t, 2, EffectiveParallelism(0))
	require.Equal(t, 2, EffectiveParallelism(-1))
}

func TestCallBudgetLimitTracksOuterBudget(t *testing.T) {
	require.Equal(t, 0, CallBudgetLimit(context.Background()))
	ctx := WithCallBudget(context.Background(), 2)
	require.Equal(t, 2, CallBudgetLimit(ctx))
	nested := WithCallBudget(ctx, 8)
	require.Equal(t, 2, CallBudgetLimit(nested))
}

func TestCallBudgetSharesSlotsAcrossNestedProjects(t *testing.T) {
	ctx := WithCallBudget(context.Background(), 1)
	child := WithCallBudget(ctx, 8)
	release, err := acquireCall(ctx)
	require.NoError(t, err)
	defer release()
	waitCtx, cancel := context.WithTimeout(child, 20*time.Millisecond)
	defer cancel()
	called := false
	_, err = RunRetryingCall(waitCtx, RetryingCallOptions[string]{Call: func(int) (string, string, time.Duration, bool, error) {
		called = true
		return "", "", 0, false, nil
	}})
	require.ErrorIs(t, err, context.DeadlineExceeded)
	require.False(t, called)
}

func TestReviewCallsShareConfiguredBudgetWithAnalysis(t *testing.T) {
	ctx := WithCallBudget(context.Background(), 2)
	started := make(chan struct{}, 2)
	release := make(chan struct{})
	done := make(chan error, 2)
	for range 2 {
		go func() {
			_, err := RunRetryingCall(ctx, RetryingCallOptions[string]{
				Operation: "ReviewKnowledge/batch",
				Call: func(int) (string, string, time.Duration, bool, error) {
					started <- struct{}{}
					<-release
					return "reviewed", "", 0, false, nil
				},
			})
			done <- err
		}()
	}
	for range 2 {
		select {
		case <-started:
		case <-time.After(time.Second):
			close(release)
			t.Fatal("two review calls did not start concurrently")
		}
	}
	waitCtx, cancel := context.WithTimeout(ctx, 20*time.Millisecond)
	defer cancel()
	called := false
	_, err := RunRetryingCall(waitCtx, RetryingCallOptions[string]{
		Operation: "AnalyzeCurrentCodebase/batch",
		Call: func(int) (string, string, time.Duration, bool, error) {
			called = true
			return "", "", 0, false, nil
		},
	})
	require.ErrorIs(t, err, context.DeadlineExceeded)
	require.False(t, called)
	close(release)
	require.NoError(t, <-done)
	require.NoError(t, <-done)
}
