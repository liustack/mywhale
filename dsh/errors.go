package dsh

import (
	"errors"
	"fmt"
	"strings"
)

// Reasons a client cannot start or go on.
var (
	ErrNotSignedIn  = errors.New("nobody is signed in to DeepSeek Harness")
	ErrLoginExpired = errors.New("the DeepSeek Harness login expired")
	// ErrSessionLogUploaded means dsh sent a session log to DeepSeek although
	// the configuration turns that off.
	ErrSessionLogUploaded = errors.New("dsh uploaded a session log")
	ErrClosed             = errors.New("dsh client is closed")
	// ErrUnresponsive means dsh is running but does not take connections.
	ErrUnresponsive = errors.New("dsh does not respond")
)

// Reasons an answer to an approval or question was not taken.
var (
	ErrAlreadyAnswered = errors.New("the request was already answered")
	ErrWithdrawn       = errors.New("the request was withdrawn")
	ErrUnknownRequest  = errors.New("no such request in this session")
	// ErrUnconfirmed means the connection broke while the answer was on its way
	// and dsh stopped asking. ApprovalDecided tells what it took.
	ErrUnconfirmed = errors.New("the answer was sent but not confirmed")
)

// ErrNothingToCompact means the conversation is too short to shorten.
var ErrNothingToCompact = errors.New("nothing to compact yet")

// ErrNotQueued means a prompt is not waiting any more, so it cannot be
// withdrawn.
var ErrNotQueued = errors.New("the prompt is not in the queue")

// ErrPromptWithdrawn means that dsh had the prompt and threw it away unread, on
// Withdraw or Stop. It never takes that request id again and does not say so.
// Send the prompt with another one.
var ErrPromptWithdrawn = errors.New("the prompt was withdrawn, dsh does not take its request id again")

// ErrOutsideHome means a session's work directory is outside its whale's Home,
// where dsh does not find the briefing.
var ErrOutsideHome = errors.New("the work directory is outside the whale's Home, the briefing would be missing")

// VersionError means this dsh was never tested with mywhale. dsh ignores
// settings it does not know without a word, so an unknown version may upload
// session logs even though we turned that off.
type VersionError struct {
	Got       string
	Supported []string
}

func (e *VersionError) Error() string {
	return fmt.Sprintf("dsh %q is not supported, tested versions: %s", e.Got, strings.Join(e.Supported, ", "))
}

// HelperError means the program that controls the computer was built from
// another dsh. They change what they say to each other from version to version.
type HelperError struct {
	Harness string // the helper is made for this one
	Got     string
}

func (e *HelperError) Error() string {
	return fmt.Sprintf("the helper that controls the computer is made for dsh %q, this is %q", e.Harness, e.Got)
}

// PartsError means dsh runs without some of its parts. It only warns about
// that on standard error.
type PartsError struct{ Warnings []string }

func (e *PartsError) Error() string {
	return "dsh could not load all parts:\n" + strings.Join(e.Warnings, "\n")
}

// PresetError means a whale cannot open sessions. The usual cause is its tool
// server: wrong token, wrong address, or not running.
type PresetError struct {
	Whale  string
	Reason string
}

func (e *PresetError) Error() string { return "dsh preset " + e.Whale + ": " + e.Reason }

// ToolsError means the model was shown other tools than the whale should have.
type ToolsError struct {
	Whale      string
	Missing    []string
	Unexpected []string
}

func (e *ToolsError) Error() string {
	return fmt.Sprintf("whale %s has the wrong tools, missing %v, unexpected %v", e.Whale, e.Missing, e.Unexpected)
}

// StartError means dsh exited or stayed silent instead of coming up.
type StartError struct {
	Problem string
	// Stderr is the end of what dsh wrote to standard error.
	Stderr string
}

func (e *StartError) Error() string {
	if e.Stderr == "" {
		return "dsh did not start: " + e.Problem
	}
	return "dsh did not start: " + e.Problem + "\n" + e.Stderr
}

// CrashError means dsh went away on its own. Start a new client with the same
// Config and continue each session with Client.OpenSession. Turns that were
// running end as Interrupted.
type CrashError struct {
	ExitCode int
	Stderr   string
}

func (e *CrashError) Error() string {
	return strings.TrimSpace(fmt.Sprintf("dsh exited with code %d\n%s", e.ExitCode, e.Stderr))
}

// ProtocolError means dsh sent something this package cannot read.
type ProtocolError struct{ Problem string }

func (e *ProtocolError) Error() string { return "dsh protocol: " + e.Problem }

func malformed(e logEvent, err error) error {
	return &ProtocolError{Problem: fmt.Sprintf("%s event %d: %v", e.Type, e.Seq, err)}
}

// RemoteError is a refusal by dsh.
type RemoteError struct {
	Method  string
	Code    string
	Message string
	Reason  string // a closer code that some refusals have
}

func (e *RemoteError) Error() string {
	return fmt.Sprintf("dsh %s: %s (%s)", e.Method, e.Message, e.Code)
}

// CompactError means the conversation was not shortened.
type CompactError struct{ Message string }

func (e *CompactError) Error() string { return "compact: " + e.Message }

// ErrorKind sorts the causes of a failed turn by what the user can do.
type ErrorKind string

// Kinds of turn errors.
const (
	NotSignedIn   ErrorKind = "not-signed-in"
	LoginExpired  ErrorKind = "login-expired"
	QuotaExceeded ErrorKind = "quota-exceeded"
	RateLimited   ErrorKind = "rate-limited"
	// Offline covers no network and a connection cut in the middle.
	Offline      ErrorKind = "offline"
	ServerFailed ErrorKind = "server-failed"
	// ModelUnavailable means that the account cannot use the model, or not the
	// way it is asked to.
	ModelUnavailable ErrorKind = "model-unavailable"
	// Refused means the request itself was rejected, trying again is useless.
	Refused ErrorKind = "refused"
	Unknown ErrorKind = "unknown"
)

// TurnError says why a turn failed.
type TurnError struct {
	Kind    ErrorKind
	Code    string
	Status  int
	Message string
}

func (e *TurnError) Error() string {
	return fmt.Sprintf("turn failed: %s: %s (%s)", e.Kind, e.Message, e.Code)
}

func kindOf(code string) ErrorKind {
	switch code {
	case "ACCOUNT_SIGN_IN_REQUIRED":
		return NotSignedIn
	case "ACCOUNT_QUOTA", "QUOTA":
		return QuotaExceeded
	case "RATE_LIMIT":
		return RateLimited
	case "TRANSPORT", "TIMEOUT", "STREAM_CLOSED":
		return Offline
	case "SERVER", "EMPTY_RESPONSE":
		return ServerFailed
	case "MODEL_UNSUPPORTED", "CLIENT_UPGRADE_REQUIRED", "UNSUPPORTED_REASONING_EFFORT":
		return ModelUnavailable
	case "INVALID_REQUEST", "AUTH", "CONTEXT_WINDOW_EXCEEDED":
		return Refused
	}
	return Unknown
}
