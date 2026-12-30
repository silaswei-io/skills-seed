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

// P1-18: acquireCall nil 防护与 sync.Once 幂等释放 + RunRetryingCall panic 时 defer release 不泄漏并发槽位
func TestP118AcquireCallNilAndSyncOnceAndPanicReleasesSlot(t *testing.T) {
	// 1) nil ctx / 无 budget ctx / 双重调用 release 均安全不 panic
	var nilCtx context.Context
	rel, err := acquireCall(nilCtx)
	require.NoError(t, err)
	rel()
	rel()

	// 2) WithCallBudget 传 nil ctx 安全回落为 context.Background()
	ctx := WithCallBudget(nilCtx, 1)
	require.Equal(t, 1, CallBudgetLimit(ctx))

	// 3) 两次调用 release() 只能归还一次令牌，不能阻塞或超发
	rel1, err := acquireCall(ctx)
	require.NoError(t, err)
	rel1()
	rel1()

	// 4) RunRetryingCall 回调发生 panic 时，defer release() 必须归还并发槽位
	require.Panics(t, func() {
		_, _ = RunRetryingCall(ctx, RetryingCallOptions[string]{
			Call: func(int) (string, string, time.Duration, bool, error) {
				panic("simulated panic inside call")
			},
		})
	})

	// 槽位已归还，后续调用可立即获取而不超时
	checkCtx, cancel := context.WithTimeout(ctx, 100*time.Millisecond)
	defer cancel()
	rel2, err := acquireCall(checkCtx)
	require.NoError(t, err, "budget slot must be released after panic via defer")
	rel2()
}
