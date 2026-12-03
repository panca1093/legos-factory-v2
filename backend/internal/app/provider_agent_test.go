package app

import "testing"

func TestProviderAgentResolvesAgy(t *testing.T) {
	for want, cmd := range map[string][]string{"antigravity": {"agy", "acp"}, "codex": {"codex-acp"}, "": {"my-wrapper"}} {
		if got := providerAgent(cmd); got != want {
			t.Fatalf("%v: %q, want %q", cmd, got, want)
		}
	}
}
