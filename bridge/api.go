package bridge

// API is the protocol version. It changes only when a request or response
// shape changes in a way old pages cannot read.
const API = 1

// Engine identifies the build (a git commit), set at link time with
// -ldflags "-X raftlab/bridge.Engine=<sha>". Shared links carry it so a page
// can tell when a link was made with a different engine.
var Engine = "dev"

// Request is one command from the page. Only the fields an op uses are read.
// Seeds and hashes are strings: JavaScript numbers lose precision above 2^53.
type Request struct {
	Op string `json:"op"`

	// open
	Seed     string `json:"seed,omitempty"`
	Mutation string `json:"mutation,omitempty"` // comma-separated, "" or "none" for correct code
	Swarm    bool   `json:"swarm,omitempty"`
	Faults   string `json:"faults,omitempty"` // "seed" (default) or "manual" (no faults)
	// Repro is the text of a repro file. It stays text until Go parses it, so
	// the seed inside never passes through a JavaScript number.
	Repro string `json:"repro,omitempty"`
	// Link is a share link (a URL or its fragment), for open. For the link
	// op it is only parsed; without it the link op makes the current run's link.
	Link string `json:"link,omitempty"`

	// fault: action "add" (with Fault), "end" or "remove" (with Index into Run.Plan)
	Action string `json:"action,omitempty"`
	Fault  *Fault `json:"fault,omitempty"`
	Index  *int   `json:"index,omitempty"`

	// forward, back
	N uint64 `json:"n,omitempty"`
	// goto
	Step uint64 `json:"step,omitempty"`
	// until, gotoTime: virtual time in nanoseconds
	T int64 `json:"t,omitempty"`
	// breaks
	Set []string `json:"set,omitempty"`
	// forward, back, goto, snapshot, holds: a breakpoint condition to
	// evaluate at the resulting step (Response.Holds)
	Expr string `json:"expr,omitempty"`
	// node
	ID uint64 `json:"id,omitempty"`
	// events: from >= 0 pages forward from that index; from < 0 returns the
	// last -from matching events. kinds keeps only those kinds, skip drops kinds.
	From  int      `json:"from,omitempty"`
	Limit int      `json:"limit,omitempty"`
	Kinds []string `json:"kinds,omitempty"`
	Skip  []string `json:"skip,omitempty"`
	// parity
	Start  string   `json:"start,omitempty"`
	Count  int      `json:"count,omitempty"`
	Repros []string `json:"repros,omitempty"` // repro file texts
}

// Response is the answer to one request. Error is set (and nothing else is
// meaningful) when the request failed.
type Response struct {
	API   int    `json:"api"`
	Error string `json:"error,omitempty"`

	Version  *Version  `json:"version,omitempty"`
	Run      *Run      `json:"run,omitempty"`
	Snapshot *Snapshot `json:"snapshot,omitempty"`
	Hit      string    `json:"hit,omitempty"`   // continue: the breakpoint that stopped the run, or ""
	Holds    *bool     `json:"holds,omitempty"` // holds: whether expr is true at the current step
	Breaks   []string  `json:"breaks,omitempty"`
	Errors   []string  `json:"errors,omitempty"` // breaks: expressions that did not parse
	Node     *NodeLog  `json:"node,omitempty"`
	Events   *Events   `json:"events,omitempty"`
	Result   *Result   `json:"result,omitempty"`
	Parity   []string  `json:"parity,omitempty"`
	Link     *LinkInfo `json:"link,omitempty"`
	Repro    string    `json:"repro,omitempty"` // repro: the repro file text
	// HistoryFrom is set by a fault edit before the cursor: the run was
	// re-executed to the same virtual time, and differs from this time on (ns).
	HistoryFrom *int64 `json:"historyFrom,omitempty"`
	// Verdict answers the check op: does the open run solve its challenge?
	Verdict *Verdict     `json:"verdict,omitempty"`
	Diff    *Diff        `json:"diff,omitempty"`
	History *HistoryInfo `json:"history,omitempty"`
	Viz     string       `json:"viz,omitempty"` // Porcupine's HTML page
}

// LinkInfo is a share link fragment (without '#').
type LinkInfo struct {
	Fragment string `json:"fragment"`
	Chars    int    `json:"chars"`
	Step     uint64 `json:"step,omitempty"`
	Engine   string `json:"engine,omitempty"` // the engine that made an r1 link
}

// Version describes the engine.
type Version struct {
	API       int        `json:"api"`
	Engine    string     `json:"engine"`
	Go        string     `json:"go"`
	Mutations []Mutation `json:"mutations"` // every mutation open accepts
}

// Mutation is one deliberate bug the engine can switch on.
type Mutation struct {
	Name string `json:"name"`
	Rule string `json:"rule"` // the rule of the protocol it breaks
}

// Run describes the opened run. Its Result fields come from a "shadow" run of
// the same options to the end, so the page can show where the run is going
// (for example a marker at the violation) before the cursor gets there.
type Run struct {
	Seed      string `json:"seed"`
	Mutations string `json:"mutations"`
	Manual    bool   `json:"manual"` // opened with no faults of its own (Manual mode)
	Edited    bool   `json:"edited"` // the schedule is not the seed's own: edited, or from a repro or link
	// LinkEngine is set when the run came from a link made by another engine
	// build; it may then replay differently.
	LinkEngine string `json:"linkEngine,omitempty"`
	// Plan is the whole fault schedule of the run, past and future, in time
	// order. Fault edits refer to its indexes.
	Plan     []Fault `json:"plan"`
	Nodes    int     `json:"nodes"`
	Clients  int     `json:"clients"`
	Duration int64   `json:"duration"` // faults stop here (ns)
	Settle   int64   `json:"settle"`
	End      int64   `json:"end"` // Duration + Settle: the run ends here
	Result   Result  `json:"result"`
	// Markers are moments of the whole run, from the shadow run, for the
	// timeline: leader elections, faults and the violation. At most MaxMarkers.
	Markers []Marker `json:"markers"`
	// Activity counts message deliveries in ActivityBuckets equal slices of
	// [0, End], from the shadow run: the signal the timeline draws as a trace.
	Activity []int `json:"activity"`
}

// ActivityBuckets is the resolution of Run.Activity.
const ActivityBuckets = 200

// Marker is one moment of the run worth showing on the timeline.
type Marker struct {
	Step   uint64 `json:"step"`
	T      int64  `json:"t"`
	Kind   string `json:"kind"` // "leader", "fault" or "violation"
	Node   uint64 `json:"node,omitempty"`
	Detail string `json:"detail,omitempty"`
}

// MaxMarkers bounds the markers of one run. Over it they are thinned evenly,
// keeping the last one (the violation, when there is one).
const MaxMarkers = 500

// Result summarises a finished run.
type Result struct {
	Property        string `json:"property"` // property that failed, "" if the run passed
	Violation       string `json:"violation,omitempty"`
	ViolationAt     int64  `json:"violationAt,omitempty"`
	ViolationStep   uint64 `json:"violationStep,omitempty"`
	Linearizability string `json:"linearizability"`
	Steps           uint64 `json:"steps"`
	TraceHash       string `json:"traceHash"`
	Ops             int    `json:"ops"`
	Completed       int    `json:"completed"`
	Leaders         int    `json:"leaders"`
	Faults          int    `json:"faults"`
}

// Snapshot is the state at the cursor. The page draws everything from it.
type Snapshot struct {
	Step      uint64      `json:"step"`
	T         int64       `json:"t"`
	State     string      `json:"state"` // "running", "done" or "violation"
	Violation string      `json:"violation,omitempty"`
	Nodes     []Node      `json:"nodes"`
	InFlight  []Message   `json:"inflight"`
	Last      []Event     `json:"last"` // events of the most recent step
	Faults    FaultsState `json:"faults"`
	Links     Links       `json:"links"`
	// Live lists the indexes in Run.Plan of faults whose effect is still on
	// at the cursor; only these can be ended (see bridge/faults.go).
	Live []int `json:"live"`
}

// Links is the state of the network at the cursor.
type Links struct {
	Blocked [][2]uint64 `json:"blocked"` // directed links that drop every message, sorted
	Slow    bool        `json:"slow"`    // a delay spike is in effect
}

// Node is one node at the cursor. LogTail holds at most TailLen entries; the
// "node" op returns the whole log.
type Node struct {
	ID          uint64     `json:"id"`
	Up          bool       `json:"up"`
	PausedUntil int64      `json:"pausedUntil"`
	Role        string     `json:"role"` // "Leader", "Candidate", "Follower", or "" when down
	Term        uint64     `json:"term"`
	Vote        uint64     `json:"vote"`
	Lead        uint64     `json:"lead"`
	Commit      uint64     `json:"commit"`
	Applied     uint64     `json:"applied"`
	Last        uint64     `json:"last"`
	Snap        uint64     `json:"snap"`
	LogLen      int        `json:"logLen"`
	LogTail     []LogEntry `json:"logTail"`
}

// TailLen is how many log entries a snapshot carries per node.
const TailLen = 16

// LogEntry is one log entry.
type LogEntry struct {
	I    uint64 `json:"i"`
	T    uint64 `json:"t"`
	Noop bool   `json:"noop,omitempty"`
	Size int    `json:"size"`
}

// NodeLog is a node's whole log (after its snapshot).
type NodeLog struct {
	ID  uint64     `json:"id"`
	Log []LogEntry `json:"log"`
}

// Message is a message in flight.
type Message struct {
	ID     uint64 `json:"id"`
	From   uint64 `json:"from"`
	To     uint64 `json:"to"`
	Sent   int64  `json:"sent"`
	Arrive int64  `json:"arrive"`
	Desc   string `json:"desc"`
}

// Event is one trace event.
type Event struct {
	Step   uint64           `json:"step"`
	T      int64            `json:"t"`
	Kind   string           `json:"kind"`
	Node   uint64           `json:"node,omitempty"`
	Peer   uint64           `json:"peer,omitempty"`
	Detail string           `json:"detail,omitempty"`
	Attrs  map[string]int64 `json:"attrs,omitempty"`
}

// Events is one page of the event stream.
type Events struct {
	From   int     `json:"from"`
	Total  int     `json:"total"`
	Events []Event `json:"events"`
}

// FaultsState is the fault schedule: what has been injected so far.
type FaultsState struct {
	Injected int     `json:"injected"`
	Schedule []Fault `json:"schedule"`
}

// Fault is one injected fault, resolved to nodes and a duration.
type Fault struct {
	At    int64    `json:"at"`
	Kind  string   `json:"kind"`
	Node  uint64   `json:"node,omitempty"`
	Peer  uint64   `json:"peer,omitempty"`
	Side  []uint64 `json:"side,omitempty"`
	Other []uint64 `json:"other,omitempty"`
	Dur   int64    `json:"dur,omitempty"`
}

// Diff is the diff op's answer: where the open run (with its mutation) and
// the same options and fault schedule with correct code first differ.
type Diff struct {
	Same          bool    `json:"same"`
	Index         int     `json:"index"`   // number of events the two runs share
	Step          uint64  `json:"step"`    // step of the first differing event in the open run
	Common        []Event `json:"common"`  // the last shared events
	Mutated       []Event `json:"mutated"` // the open run's first events after the divergence
	Correct       []Event `json:"correct"` // correct code's first events after it
	MutatedResult Result  `json:"mutatedResult"`
	CorrectResult Result  `json:"correctResult"`
	MutatedEvents int     `json:"mutatedEvents"`
	CorrectEvents int     `json:"correctEvents"`
}

// HistoryInfo is the history op's answer: the shadow run's client
// operations, ordered by call time.
type HistoryInfo struct {
	Ops             []ClientOp `json:"ops"`
	Total           int        `json:"total"`   // operations in the run; more than len(ops) if capped
	Unknown         int        `json:"unknown"` // operations in the run that never got an answer
	Linearizability string     `json:"linearizability"`
}

// ClientOp is one client operation. Steps are those of the client-call and
// client-ok events; an operation with no answer has no return step.
type ClientOp struct {
	Client     int    `json:"client"`
	Op         string `json:"op"`     // get(k1), put(k1, "v") or append(k1, "v")
	Result     string `json:"result"` // a get's value (quoted), "ok", or "" when unknown
	Unknown    bool   `json:"unknown,omitempty"`
	Call       int64  `json:"call"`   // ns
	Return     int64  `json:"return"` // ns; for an unknown one, when the client gave up or the run ended
	CallStep   uint64 `json:"callStep"`
	ReturnStep uint64 `json:"returnStep,omitempty"`
}
