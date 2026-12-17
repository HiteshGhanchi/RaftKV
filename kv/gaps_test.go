package kv

import "testing"

// Tests added after mutation testing of kv/ (docs/MUTANTS.md) showed
// behaviour that no existing test pinned down.

// Every strict prefix of a snapshot or a command is rejected as corrupt, so
// is one with a byte too many, and
// the store is left unchanged by a failed restore.
func TestTruncatedEncodingsAreRejected(t *testing.T) {
	s := NewStore(true)
	s.Apply(Command{ClientID: 1, Seq: 4, Op: OpPut, Key: "k", Value: "value"})
	s.Apply(Command{ClientID: 2, Seq: 1, Op: OpGet, Key: "k"})
	snap := s.Snapshot()
	for n := 0; n < len(snap); n++ {
		r := NewStore(true)
		r.Apply(Command{ClientID: 9, Seq: 1, Op: OpPut, Key: "old", Value: "x"})
		if err := r.Restore(snap[:n]); err == nil {
			t.Fatalf("restored a %d/%d-byte prefix of a snapshot", n, len(snap))
		}
		if r.Get("old") != "x" || r.Len() != 1 {
			t.Fatalf("a failed restore changed the store")
		}
	}
	if err := NewStore(true).Restore(append(snap, 0)); err == nil {
		t.Fatal("restored a snapshot with a trailing byte")
	}
	cmd := Command{ClientID: 300, Seq: 70000, Op: OpAppend, Key: "key", Value: "val"}.Encode()
	for n := 0; n < len(cmd); n++ {
		if _, err := DecodeCommand(cmd[:n]); err == nil {
			t.Fatalf("decoded a %d/%d-byte prefix of a command", n, len(cmd))
		}
	}
	if _, err := DecodeCommand(append(cmd, 0)); err == nil {
		t.Fatal("decoded a command with a trailing byte")
	}
}

// A command older than the client's last answered one (the client gave up on
// it and moved on) is neither applied nor answered with another command's
// result (thesis §6.3).
func TestOlderCommandIsIgnored(t *testing.T) {
	s := NewStore(true)
	s.Apply(Command{ClientID: 1, Seq: 1, Op: OpPut, Key: "a", Value: "1"})
	s.Apply(Command{ClientID: 1, Seq: 3, Op: OpGet, Key: "a"})
	if got := s.Apply(Command{ClientID: 1, Seq: 2, Op: OpAppend, Key: "a", Value: "2"}); got != "" {
		t.Fatalf("older command answered %q, want empty", got)
	}
	if s.Get("a") != "1" {
		t.Fatalf("older command was applied: a = %q", s.Get("a"))
	}
}
