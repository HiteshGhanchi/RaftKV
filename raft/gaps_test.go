package raft

import (
	"slices"
	"testing"

	"raftlab/sim"
)

// Tests added after automatic mutation testing (docs/MUTANTS.md) showed
// behaviour that no existing test pinned down.

// A delayed or duplicated AppendEntries can start below a follower's
// snapshot (the follower compacted, or installed a snapshot, after the
// message was sent). Entries inside the snapshot are committed and must be
// skipped, never appended again (Figure 2 receiver rules 3-4).
func TestAppendEntriesBelowSnapshotIsIgnored(t *testing.T) {
	l := newLog(&Snapshot{Index: 3, Term: 1}, logOf(1, 1, 1, 2, 2), 3)
	last, ok := l.maybeAppend(1, 1, 3, []Entry{{Term: 1, Index: 2}, {Term: 1, Index: 3}, {Term: 2, Index: 4}, {Term: 2, Index: 5}})
	if !ok || last != 5 {
		t.Fatalf("got ok=%v last=%d, want true 5", ok, last)
	}
	var idx []uint64
	for _, e := range l.entries {
		idx = append(idx, e.Index)
	}
	if l.lastIndex() != 5 || !slices.Equal(idx, []uint64{4, 5}) {
		t.Fatalf("after a stale AppendEntries: lastIndex=%d entries=%v, want 5 and [4 5]", l.lastIndex(), idx)
	}
}

// Installing a snapshot whose last entry the follower already has keeps the
// entries after it and moves the commit index up to the snapshot (Figure 13
// receiver rule 6).
func TestRestoreKeepsMatchingSuffixAndAdvancesCommit(t *testing.T) {
	l := newLog(nil, logOf(1, 1, 2, 2, 3), 1)
	l.restore(&Snapshot{Index: 3, Term: 2})
	if l.lastIndex() != 5 || len(l.entries) != 2 || l.entries[0].Index != 4 {
		t.Fatalf("matching suffix not kept: lastIndex=%d entries=%v", l.lastIndex(), terms(l.entries))
	}
	if l.committed < 3 {
		t.Fatalf("commit = %d after installing a snapshot at 3", l.committed)
	}
}

// Zero values in Config get documented defaults; set values are kept.
func TestNewAppliesConfigDefaults(t *testing.T) {
	peers := []NodeID{1, 2, 3}
	n := New(Config{ID: 1, Peers: peers, Rand: sim.NewRand(1)})
	if n.cfg.ElectionTick != 10 || n.cfg.HeartbeatTick != 1 || n.cfg.MaxEntriesPerMsg != 256 {
		t.Fatalf("defaults: election %d heartbeat %d maxEntries %d, want 10 1 256", n.cfg.ElectionTick, n.cfg.HeartbeatTick, n.cfg.MaxEntriesPerMsg)
	}
	n = New(Config{ID: 1, Peers: peers, Rand: sim.NewRand(1), ElectionTick: 7, HeartbeatTick: 3, MaxEntriesPerMsg: 5})
	if n.cfg.ElectionTick != 7 || n.cfg.HeartbeatTick != 3 || n.cfg.MaxEntriesPerMsg != 5 {
		t.Fatalf("set values changed: election %d heartbeat %d maxEntries %d", n.cfg.ElectionTick, n.cfg.HeartbeatTick, n.cfg.MaxEntriesPerMsg)
	}
}

// With HeartbeatTick = 3 a leader sends heartbeats on every third tick only.
func TestLeaderSendsHeartbeatEveryHeartbeatTick(t *testing.T) {
	tn := newTestNet(t, 3, func(c *Config) { c.HeartbeatTick = 3 })
	tn.nodes[1].Campaign()
	tn.drain()
	ld := tn.nodes[1]
	var sentAt []int
	for tick := 1; tick <= 7; tick++ {
		ld.Tick()
		for ld.HasReady() {
			rd := ld.Ready()
			for _, m := range rd.Messages {
				if m.Type == MsgHeartbeat && !slices.Contains(sentAt, tick) {
					sentAt = append(sentAt, tick)
				}
			}
			ld.Advance(rd)
		}
	}
	if !slices.Equal(sentAt, []int{3, 6}) {
		t.Fatalf("heartbeats on ticks %v, want [3 6]", sentAt)
	}
}

// After an election every node reports the new leader.
func TestEveryNodeKnowsTheLeader(t *testing.T) {
	tn := newTestNet(t, 3, nil)
	tn.nodes[1].Campaign()
	tn.drain()
	for _, id := range tn.ids {
		if got := tn.nodes[id].Status().Lead; got != 1 {
			t.Errorf("node %d thinks the leader is %d, want 1", id, got)
		}
	}
}

// Campaign on a leader does nothing (it must not start a new term).
func TestCampaignOnLeaderIsNoop(t *testing.T) {
	tn := newTestNet(t, 3, nil)
	tn.nodes[1].Campaign()
	tn.drain()
	term := tn.nodes[1].term
	tn.nodes[1].Campaign()
	if tn.nodes[1].state != Leader || tn.nodes[1].term != term {
		t.Fatalf("Campaign on a leader changed state to %s term %d (was term %d)", tn.nodes[1].state, tn.nodes[1].term, term)
	}
}

// CheckQuorum keeps a leader that hears from exactly a majority: 3 of 5,
// counting itself (thesis §6.2).
func TestCheckQuorumKeepsLeaderWithBareMajority(t *testing.T) {
	tn := newTestNet(t, 5, nil)
	tn.nodes[1].Campaign()
	tn.drain()
	tn.isolate(4)
	tn.isolate(5)
	for range 3 * tn.nodes[1].cfg.ElectionTick {
		tn.nodes[1].Tick()
		tn.drain()
	}
	if tn.nodes[1].state != Leader {
		t.Fatal("leader with a bare majority of live followers stepped down")
	}
}

// Reads waiting for a heartbeat round belong to one term. A leader that
// steps down drops them, so they can never be released later with an index
// from the old term.
func TestPendingReadsDroppedOnStepDown(t *testing.T) {
	tn := newTestNet(t, 3, nil)
	tn.nodes[1].Campaign()
	tn.drain()
	ld := tn.nodes[1]
	if err := ld.ReadIndex(7); err != nil {
		t.Fatal(err)
	}
	if len(ld.reads) == 0 {
		t.Fatal("read was not pending")
	}
	ld.Step(Message{Type: MsgHeartbeat, From: 2, To: 1, Term: ld.term + 1})
	if ld.state == Leader || len(ld.reads) != 0 {
		t.Fatalf("after stepping down: state %s, %d pending reads, want follower and 0", ld.state, len(ld.reads))
	}
}

// A leader deposed by CheckQuorum no longer names itself as the leader
// (clients use this hint to find the real leader).
func TestDeposedLeaderForgetsItself(t *testing.T) {
	tn := newTestNet(t, 3, nil)
	tn.nodes[1].Campaign()
	tn.drain()
	tn.isolate(1)
	for range 3 * tn.nodes[1].cfg.ElectionTick {
		tn.nodes[1].Tick()
		tn.drain()
	}
	if st := tn.nodes[1].Status(); st.State == Leader || st.Lead == 1 {
		t.Fatalf("deposed leader: state %s, lead %d; want not leader and not itself", st.State, st.Lead)
	}
}

// CheckQuorum runs once per election timeout, not on every tick: with
// heartbeats every third tick, a healthy leader keeps its role.
func TestCheckQuorumWithSlowHeartbeatsKeepsHealthyLeader(t *testing.T) {
	tn := newTestNet(t, 3, func(c *Config) { c.HeartbeatTick = 3 })
	tn.nodes[1].Campaign()
	tn.drain()
	for range 4 * tn.nodes[1].cfg.ElectionTick {
		tn.nodes[1].Tick()
		tn.drain()
	}
	if tn.nodes[1].state != Leader {
		t.Fatal("healthy leader stepped down under CheckQuorum")
	}
}

// A vote request in a higher term comes from a candidate, not a leader, so
// it clears the follower's idea of who leads; it must not name the candidate.
func TestHigherTermVoteRequestClearsLeaderHint(t *testing.T) {
	tn := newTestNet(t, 3, nil)
	tn.nodes[1].Campaign()
	tn.drain()
	f := tn.nodes[3]
	f.Step(Message{Type: MsgVote, From: 2, To: 3, Term: f.term + 1, LogTerm: f.log.lastTerm(), Index: f.log.lastIndex()})
	if got := f.Status().Lead; got != None {
		t.Fatalf("after a higher-term vote request the leader hint is %d, want none", got)
	}
}

// Figure 2, Candidates: if AppendEntries is received from the new leader,
// convert to follower.
func TestCandidateStepsDownOnAppendFromLeader(t *testing.T) {
	tn := newTestNet(t, 3, nil)
	c := tn.nodes[2]
	c.Campaign()
	if c.state != Candidate {
		t.Fatalf("state %s, want candidate", c.state)
	}
	c.Step(Message{Type: MsgApp, From: 1, To: 2, Term: c.term})
	if st := c.Status(); st.State != Follower || st.Lead != 1 {
		t.Fatalf("after AppendEntries from the term's leader: state %s lead %d, want follower 1", st.State, st.Lead)
	}
}

// A follower being probed gets one AppendEntries at a time: the leader
// waits for the answer before sending more (flow control).
func TestProbingFollowerGetsOneAppendAtATime(t *testing.T) {
	tn := newTestNet(t, 3, nil)
	tn.isolate(2) // node 2 never answers, so it stays in the probing state
	ld := tn.nodes[1]
	ld.Campaign()
	tn.drain()
	if ld.state != Leader {
		t.Fatal("no leader")
	}
	sent := 0
	for i := range 4 {
		if _, _, err := ld.Propose([]byte{byte(i)}); err != nil {
			t.Fatal(err)
		}
		for ld.HasReady() {
			rd := ld.Ready()
			for _, m := range rd.Messages {
				if m.To == 2 && m.Type == MsgApp {
					sent++
				}
			}
			ld.Advance(rd)
		}
	}
	if sent != 0 {
		t.Fatalf("%d more AppendEntries sent to a probing follower that has not answered, want 0", sent)
	}
}

// Without CheckQuorum a leader keeps its role even when it hears from no one;
// stepping down is CheckQuorum's job only (thesis §6.2).
func TestWithoutCheckQuorumIsolatedLeaderKeepsRole(t *testing.T) {
	tn := newTestNet(t, 3, func(c *Config) { c.CheckQuorum = false })
	tn.nodes[1].Campaign()
	tn.drain()
	tn.isolate(1)
	for range 3 * tn.nodes[1].cfg.ElectionTick {
		tn.nodes[1].Tick()
		tn.drain()
	}
	if tn.nodes[1].state != Leader {
		t.Fatal("leader without CheckQuorum stepped down")
	}
}

// A higher term learned from a response sends no message, but it is still
// persistent state (Figure 2: currentTerm is updated on stable storage), so
// the node must report work and hand out the new term in the next Ready.
func TestHigherTermFromResponseIsPersisted(t *testing.T) {
	tn := newTestNet(t, 3, nil)
	tn.nodes[1].Campaign()
	tn.drain()
	ld := tn.nodes[1]
	newTerm := ld.term + 1
	ld.Step(Message{Type: MsgAppResp, From: 2, To: 1, Term: newTerm, Reject: true})
	if !ld.HasReady() {
		t.Fatal("no Ready after the term changed")
	}
	if rd := ld.Ready(); rd.HardState.Term != newTerm {
		t.Fatalf("Ready.HardState.Term = %d, want %d", rd.HardState.Term, newTerm)
	}
}

// A delayed success reply for an older index must not move matchIndex
// backwards (Figure 2: matchIndex increases monotonically).
func TestStaleAppendReplyDoesNotLowerMatch(t *testing.T) {
	tn := newTestNet(t, 3, nil)
	tn.nodes[1].Campaign()
	tn.drain()
	ld := tn.nodes[1]
	if _, _, err := ld.Propose([]byte("x")); err != nil {
		t.Fatal(err)
	}
	tn.drain()
	match := ld.prs[2].match
	if match < 2 {
		t.Fatalf("match for node 2 is %d after replication, want at least 2", match)
	}
	ld.Step(Message{Type: MsgAppResp, From: 2, To: 1, Term: ld.term, Index: match - 1})
	if got := ld.prs[2].match; got != match {
		t.Fatalf("stale reply moved match from %d to %d", match, got)
	}
}
