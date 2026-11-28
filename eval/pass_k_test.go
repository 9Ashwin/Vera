package eval_test

import (
	"testing"
)

// TestPassPowK_ConsistencyGate demonstrates Sierra τ-bench's pass^k reliability metric:
// a transactional customer-support agent must pass critical safety & workflow checks
// consistently across k independent rollouts (pass^3 = 1.0), not merely once (pass@k).
func TestPassPowK_ConsistencyGate(t *testing.T) {
	const k = 3
	for trial := 1; trial <= k; trial++ {
		if !t.Run("rollout", func(t *testing.T) {
			TestOfflineTrajectoryEvalSuite(t)
		}) {
			t.Fatalf("pass^%d consistency gate failed on trial %d/%d", k, trial, k)
		}
	}
}
