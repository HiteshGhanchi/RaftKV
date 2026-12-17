package storage

import (
	"bytes"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"slices"
	"testing"

	"raftlab/raft"
	"raftlab/sim"
	"raftlab/vfs"
)

// Tests added after mutation testing of storage/ (docs/MUTANTS.md) showed
// behaviour that no existing test pinned down.

// Every strict prefix of an encoded entry is reported as truncated, and two
// entries read back to back from one buffer both decode correctly.
func TestDecoderRejectsTruncatedEntries(t *testing.T) {
	e := raft.Entry{Term: 300, Index: 70000, Type: raft.EntryNoop, Data: []byte("payload")}
	full := EncodeEntry(nil, e)
	for n := 0; n < len(full); n++ {
		d := &decoder{b: full[:n]}
		decodeEntry(d)
		if d.err == nil {
			t.Fatalf("prefix of %d/%d bytes decoded without error", n, len(full))
		}
	}
	e2 := raft.Entry{Term: 301, Index: 70001, Data: []byte("second")}
	d := &decoder{b: EncodeEntry(full, e2)}
	got1, got2 := decodeEntry(d), decodeEntry(d)
	if d.err != nil || got1.Index != e.Index || string(got1.Data) != "payload" || got2.Index != e2.Index || string(got2.Data) != "second" {
		t.Fatalf("back-to-back decode: %+v %+v err %v", got1, got2, d.err)
	}
}

// A record whose checksum is valid but whose body is truncated, or has a byte
// too many, is treated as the end of the log, never applied (defence behind the CRC).
func TestReplayStopsAtMalformedRecord(t *testing.T) {
	for _, c := range []struct {
		typ      byte
		trailing bool
	}{{recEntry, false}, {recHardState, false}, {recEntry, true}, {recHardState, true}} {
		typ, trailing := c.typ, c.trailing
		disk := sim.NewDisk(sim.NewRand(1))
		s, _ := mustOpen(t, disk, Options{})
		s.Save(raft.HardState{Term: 1, Commit: 1}, ents(1, 1, 1), true)
		good, _ := disk.ReadFile(walFile)

		body := EncodeEntry(nil, raft.Entry{Term: 1, Index: 3, Data: []byte("xyz")})
		if typ == recHardState {
			body = encodeHardState(nil, raft.HardState{Term: 9, Vote: 1, Commit: 2})
		}
		if trailing {
			body = append(body, 0) // one byte too many, but checksummed as is
		} else {
			body = body[:len(body)-1] // truncated, but checksummed as is
		}
		rec := make([]byte, headerSize, headerSize+len(body))
		rec[8] = typ
		rec = append(rec, body...)
		binary.LittleEndian.PutUint32(rec, uint32(len(body)))
		binary.LittleEndian.PutUint32(rec[4:], crc32.Checksum(rec[8:], crcTable))
		disk.WriteFileAtomic(walFile, append(slices.Clone(good), rec...))

		_, st := mustOpen(t, disk, Options{})
		if len(st.Entries) != 2 || st.HardState != (raft.HardState{Term: 1, Commit: 1}) || st.TornBytes != len(rec) {
			t.Fatalf("type %d: entries %v hard state %+v torn %d; want the 2 good entries, the old hard state, %d torn bytes",
				typ, indexTerms(st.Entries), st.HardState, st.TornBytes, len(rec))
		}
	}
}

// A snapshot file whose checksum does not match is an error, even when its
// body would decode (the old test's garbage also failed decoding).
func TestSnapshotChecksumIsChecked(t *testing.T) {
	disk := sim.NewDisk(sim.NewRand(1))
	p := writeSnapshotFile(&raft.Snapshot{Index: 3, Term: 2, Data: []byte("kv")})
	p[0] ^= 0xff
	disk.WriteFileAtomic(snapFile, p)
	if _, _, err := Open(disk, Options{}); err == nil {
		t.Fatal("opened a snapshot with a bad checksum")
	}
	long := append(writeSnapshotFile(&raft.Snapshot{Index: 3, Term: 2}), 0)
	binary.LittleEndian.PutUint32(long, crc32.Checksum(long[4:], crcTable))
	if _, err := readSnapshotFile(long); err == nil {
		t.Fatal("a snapshot with a trailing byte was accepted")
	}
	for _, short := range [][]byte{nil, {1, 2, 3}, {0, 0, 0, 0}} {
		if _, err := readSnapshotFile(short); err == nil {
			t.Fatalf("readSnapshotFile(%v) succeeded", short)
		}
	}
}

// When the log agrees with the snapshot, recovery keeps exactly the entries
// after it (Figure 13, receiver rule 6).
func TestRecoveryDropsEntriesCoveredBySnapshot(t *testing.T) {
	disk := sim.NewDisk(sim.NewRand(1))
	s, _ := mustOpen(t, disk, Options{})
	s.Save(raft.HardState{Term: 2, Commit: 5}, ents(1, 1, 1, 2, 2, 2), true)
	disk.WriteFileAtomic(snapFile, writeSnapshotFile(&raft.Snapshot{Index: 3, Term: 2}))
	disk.Crash()
	_, st := mustOpen(t, disk, Options{})
	if got := indexTerms(st.Entries); !slices.Equal(got, []string{"4/2", "5/2"}) {
		t.Fatalf("entries %v, want 4/2 5/2", got)
	}
}

// Rewriting the log for a snapshot writes only the new records, not leftovers
// from an earlier Save.
func TestSnapshotLogRewriteHasNoLeftovers(t *testing.T) {
	snap := &raft.Snapshot{Index: 2, Term: 1}
	hs := raft.HardState{Term: 1, Commit: 2}
	a := sim.NewDisk(sim.NewRand(1))
	sa, _ := mustOpen(t, a, Options{})
	sa.Save(raft.HardState{Term: 1}, ents(1, 1, 1, 1), true)
	if err := sa.SaveSnapshot(snap, hs, ents(3, 1)); err != nil {
		t.Fatal(err)
	}
	b := sim.NewDisk(sim.NewRand(1))
	sb, _ := mustOpen(t, b, Options{})
	if err := sb.SaveSnapshot(snap, hs, ents(3, 1)); err != nil {
		t.Fatal(err)
	}
	wa, _ := a.ReadFile(walFile)
	wb, _ := b.ReadFile(walFile)
	if !bytes.Equal(wa, wb) {
		t.Fatalf("rewritten log is %d bytes after an earlier Save, %d without", len(wa), len(wb))
	}
}

// Bytes and Syncs count what was written and fsynced (used by benchmarks).
func TestSaveCountsBytesAndSyncs(t *testing.T) {
	disk := sim.NewDisk(sim.NewRand(1))
	s, _ := mustOpen(t, disk, Options{})
	s.Save(raft.HardState{Term: 1}, ents(1, 1, 1), true)
	s.Save(raft.HardState{Term: 1}, ents(3, 1), false)
	w, _ := disk.ReadFile(walFile)
	if s.Bytes != uint64(len(w)) || s.Syncs != 1 {
		t.Fatalf("Bytes %d Syncs %d, want %d and 1", s.Bytes, s.Syncs, len(w))
	}
	s.SaveSnapshot(&raft.Snapshot{Index: 3, Term: 1}, raft.HardState{Term: 1, Commit: 3}, nil)
	if s.Syncs != 3 {
		t.Fatalf("Syncs %d after a snapshot, want 3", s.Syncs)
	}
}

// failFS fails one operation; everything else goes to the simulated disk.
type failFS struct {
	*sim.Disk
	op, name string
}

var errInjected = errors.New("injected I/O error")

func (f failFS) fail(op, name string) bool { return f.op == op && (f.name == "" || f.name == name) }

func (f failFS) ReadFile(name string) ([]byte, error) {
	if f.fail("read", name) {
		return nil, errInjected
	}
	return f.Disk.ReadFile(name)
}

func (f failFS) Truncate(name string, size int64) error {
	if f.fail("truncate", name) {
		return errInjected
	}
	return f.Disk.Truncate(name, size)
}

func (f failFS) OpenAppend(name string) (vfs.File, error) {
	if f.fail("open", name) {
		return nil, errInjected
	}
	file, err := f.Disk.OpenAppend(name)
	if err == nil && f.op == "write" {
		return failFile{file}, nil
	}
	return file, err
}

func (f failFS) WriteFileAtomic(name string, data []byte) error {
	if f.fail("atomic", name) {
		return errInjected
	}
	return f.Disk.WriteFileAtomic(name, data)
}

type failFile struct{ vfs.File }

func (failFile) Write([]byte) (int, error) { return 0, errInjected }

// Every I/O error is returned to the caller, never ignored.
func TestIOErrorsAreReturned(t *testing.T) {
	setup := func() *sim.Disk {
		d := sim.NewDisk(sim.NewRand(1))
		s, _ := mustOpen(t, d, Options{})
		s.Save(raft.HardState{Term: 1}, ents(1, 1, 1), true)
		s.Save(raft.HardState{Term: 1}, ents(3, 1, 1), false)
		d.WriteFileAtomic(snapFile, writeSnapshotFile(&raft.Snapshot{Index: 1, Term: 1}))
		return d
	}
	for _, c := range []struct{ op, name string }{{"read", snapFile}, {"read", walFile}, {"open", walFile}} {
		if _, _, err := Open(failFS{setup(), c.op, c.name}, Options{}); !errors.Is(err, errInjected) {
			t.Errorf("Open with %s %s failing: err %v", c.op, c.name, err)
		}
	}
	// A torn tail must be cut off; a failing truncate is an error.
	torn := false
	for seed := uint64(0); seed < 50 && !torn; seed++ {
		d := sim.NewDisk(sim.NewRand(seed))
		s, _ := mustOpen(t, d, Options{})
		s.Save(raft.HardState{Term: 1}, ents(1, 1), true)
		s.Save(raft.HardState{Term: 1}, ents(2, 1, 1, 1), false)
		d.Crash()
		if _, st, err := Open(failFS{d, "truncate", ""}, Options{}); st.TornBytes > 0 {
			torn = true
			if !errors.Is(err, errInjected) {
				t.Errorf("Open with a failing truncate: err %v", err)
			}
		}
	}
	if !torn {
		t.Fatal("no seed produced a torn tail")
	}

	s, _ := mustOpen(t, failFS{setup(), "write", ""}, Options{})
	if err := s.Save(raft.HardState{Term: 2}, ents(6, 2), true); !errors.Is(err, errInjected) {
		t.Errorf("Save with a failing write: err %v", err)
	}
	snap := &raft.Snapshot{Index: 3, Term: 1}
	for _, c := range []struct{ op, name string }{{"atomic", snapFile}, {"atomic", walFile}} {
		s, _ := mustOpen(t, failFS{setup(), c.op, c.name}, Options{})
		if err := s.SaveSnapshot(snap, raft.HardState{Term: 1, Commit: 3}, nil); !errors.Is(err, errInjected) {
			t.Errorf("SaveSnapshot with %s %s failing: err %v", c.op, c.name, err)
		}
	}
	// Reopening the rewritten log for appending can fail too.
	d := setup()
	s, _ = mustOpen(t, d, Options{})
	s.fs = failFS{d, "open", walFile}
	if err := s.SaveSnapshot(snap, raft.HardState{Term: 1, Commit: 3}, nil); !errors.Is(err, errInjected) {
		t.Errorf("SaveSnapshot with a failing reopen: err %v", err)
	}
}
