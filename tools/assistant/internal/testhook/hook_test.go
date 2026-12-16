package testhook

import "testing"

func TestEnvFollowsTheBuildTag(t *testing.T) {
	t.Setenv("AKAM_KIT_URL_BASE", "/some/file")
	got := Env("AKAM_KIT_URL_BASE")
	if Compiled && got != "/some/file" {
		t.Fatalf("test build must honour the hook, got %q", got)
	}
	if !Compiled && got != "" {
		t.Fatalf("release build must ignore the hook, got %q", got)
	}
}
