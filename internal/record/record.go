// Package record holds the values that every other package passes around: the contract, one run and what was around it.
package record

import "time"

// Speeds are the three speeds a provider promises for one direction, in kbit/s.
type Speeds struct {
	Max    int64
	Normal int64
	Min    int64
}

// Contract is what the provider promised. The speeds are taken as the speed of the payload, as the guidance of BEREC asks.
type Contract struct {
	ID    int64
	SetAt time.Time
	Down  Speeds
	Up    Speeds
}

// Link is the kind of connection between this computer and the network.
type Link string

// The kinds of link that can be told apart.
const (
	LinkEthernet Link = "ethernet"
	LinkWiFi     Link = "wifi"
	LinkVPN      Link = "vpn"
	LinkOther    Link = "other"
	LinkUnknown  Link = "unknown"
)

// Unknown marks a number that could not be read. It is never a measurement.
const Unknown = -1

// Surroundings is what was read from this computer around one run.
type Surroundings struct {
	Link      Link
	LinkMbit  int
	CPUBefore float64
	CPUDuring float64
	IdleRx    int64
	IdleTx    int64
	// IdleAfterRx and IdleAfterTx are the traffic of other programs in the seconds after the test.
	IdleAfterRx int64
	IdleAfterTx int64
	ForeignDown int64
	ForeignUp   int64
	// ForeignDownOpp is the traffic of other programs in the other direction (sent) during the download test, and
	// ForeignUpOpp the traffic received during the upload test. They are 0 where the system gives no count.
	ForeignDownOpp int64
	ForeignUpOpp   int64
	// OwnDown and OwnUp are what the system counted for the connections of the test itself, and record.Unknown when it
	// does not say.
	OwnDown int64
	OwnUp   int64
	// ServerPrivate says that the address of the test server is this computer or in a private network.
	ServerPrivate bool
}

// Origin tells whether a run was planned or asked for.
type Origin string

// The two origins of a run.
const (
	OriginPlan   Origin = "plan"
	OriginManual Origin = "manual"
)

// State is how far a run got.
type State string

// The states of a run.
const (
	StateRunning     State = "running"
	StateDone        State = "done"
	StateFailed      State = "failed"
	StateNotMeasured State = "not_measured"
)

// Why a run failed or was not measured.
const (
	ReasonMissed        = "missed"
	ReasonSlept         = "slept"
	ReasonDataLimit     = "data_limit"
	ReasonRefused       = "server_refused"
	ReasonInterrupted   = "interrupted"
	ReasonDNS           = "dns"
	ReasonConnect       = "connect"
	ReasonTimeout       = "timeout"
	ReasonAborted       = "aborted"
	ReasonProtocol      = "protocol"
	ReasonServerUnknown = "no_server"
	ReasonUnreachable   = "server_unreachable"
	ReasonServerLocal   = "server_local"
)

// Server kinds.
const (
	ServerOwn  = "own"
	ServerMLab = "mlab"
)

// Run is one planned or requested measurement, whatever came of it.
type Run struct {
	ID         int64
	ContractID int64
	// At is the moment the test really began. PlannedAt is the moment it was planned for, and zero for a run that was asked for.
	At          time.Time
	PlannedAt   time.Time
	Day         string
	Origin      Origin
	State       State
	Reason      string
	Detail      string
	ServerKind  string
	ServerHost  string
	Connections int
	Seconds     int
	DownBps     int64
	UpBps       int64
	DownBytes   int64
	UpBytes     int64
	DataBytes   int64
	RTTMillis   float64
	Around      Surroundings
}
