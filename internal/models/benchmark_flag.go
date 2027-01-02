package models

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

// This file says what a flag on a benchmark is, when an acceptance counts, and
// which answers the decision about a flag takes.

// BenchmarkFlag is open while a benchmark is worse or over target in an
// environment. Its decision asks what to do about it.
type BenchmarkFlag struct {
	ID              uuid.UUID  `json:"id"`
	BenchmarkID     uuid.UUID  `json:"-"`
	Environment     string     `json:"environment"`
	OpenedAt        time.Time  `json:"opened_at"`
	DecisionKey     string     `json:"decision_key" doc:"The decision that asks what to do, or was answered."`
	TicketID        *uuid.UUID `json:"ticket_id,omitempty"`
	TicketDisplayID string     `json:"ticket_display_id,omitempty" doc:"The ticket that an answer asked for. The flag stays open with it."`
	// TicketClosed says whether another may be filed.
	TicketClosed  bool     `json:"-"`
	AcceptedUntil string   `json:"accepted_until,omitempty" doc:"The last day, in UTC, that an acceptance counts."`
	AcceptedValue *float64 `json:"accepted_value,omitempty" doc:"The result that was accepted. The acceptance ends when a later one is worse than it by more than the limit, when one misses the target or is worse than the baseline and the accepted one was not, when its run is voided, and when the benchmark is held to another baseline or method or to something stricter."`
	AcceptedBy    string   `json:"accepted_by,omitempty"`
	Accepted      bool     `json:"accepted" doc:"Whether an acceptance counts now, by the day and the newest result."`

	// AskedAgain is why its question was asked another time.
	AskedAgain string `json:"-"`
}

// day is how a date is written. Dates compare as texts.
const day = "2006-01-02"

// AcceptanceDays is how long a result is accepted unless another date is given.
const AcceptanceDays = 90

// AcceptanceEnded says why the flag's acceptance no longer counts for a result
// of value, or nothing while it does. The flag must have one. It covers what was
// wrong with the accepted result: one that was only worse than the baseline says
// nothing of a missed target, and the other way round.
func (f *BenchmarkFlag) AcceptanceEnded(b *Benchmark, baseline *float64, value float64, now time.Time) string {
	judge := func(v float64) BenchmarkVerdict {
		return JudgeBenchmark(b, baseline, &BenchmarkResult{First: &BenchmarkMeasurement{Value: v}})
	}
	accepted, is := judge(*f.AcceptedValue), judge(value)
	margin := *f.AcceptedValue * b.LimitPercent / 100
	if b.Better == HigherIsBetter {
		margin = -margin
	}
	switch {
	case now.UTC().Format(day) > f.AcceptedUntil:
		return "its last day has passed"
	case b.Better.beyond(*f.AcceptedValue+margin, value):
		return "the result is worse than the accepted one by more than the limit"
	case is.OverTarget && !accepted.OverTarget:
		return "the result misses the target, which the accepted one met"
	case is.State == BenchmarkWorse && accepted.State != BenchmarkWorse:
		return "the result is worse than the baseline by more than the limit, which the accepted one was not"
	}
	return ""
}

// BenchmarkAnswerKind is what an answer about a flag asks Hadron to do.
type BenchmarkAnswerKind int

const (
	AnswerFileTicket BenchmarkAnswerKind = iota + 1
	AnswerAccept
	AnswerBaseline
	AnswerTarget
	AnswerEndAcceptance
)

// BenchmarkAnswer is an answer about a flag, read from its text.
type BenchmarkAnswer struct {
	Kind  BenchmarkAnswerKind
	Until string  // for AnswerAccept
	Value float64 // the result accepted, or the new number
	Unit  string  // for AnswerAccept, empty when it does not say
}

const (
	textFileTicket    = "File a ticket"
	textEndAcceptance = "End the acceptance"
)

// Text is the answer as it is kept.
func (a BenchmarkAnswer) Text() string {
	number := strconv.FormatFloat(a.Value, 'f', -1, 64)
	switch a.Kind {
	case AnswerFileTicket:
		return textFileTicket
	case AnswerAccept:
		return "Accept " + number + " " + a.Unit + " until " + a.Until
	case AnswerBaseline:
		return "Change the baseline to " + number
	case AnswerTarget:
		return "Change the target to " + number
	}
	return textEndAcceptance
}

// BenchmarkOptions are the answers offered about a result that is bad by v, or
// that is accepted. Accepting names the result, so that nobody accepts another
// than they read.
func BenchmarkOptions(v BenchmarkVerdict, value float64, unit string, accepted bool) []string {
	options := []string{textFileTicket, fmt.Sprintf("Accept %s %s for %d days", strconv.FormatFloat(value, 'f', -1, 64), unit, AcceptanceDays)}
	if v.State == BenchmarkWorse {
		options = append(options, BenchmarkAnswer{Kind: AnswerBaseline, Value: value}.Text())
	}
	if v.OverTarget {
		options = append(options, BenchmarkAnswer{Kind: AnswerTarget, Value: value}.Text())
	}
	if accepted {
		options = append(options, textEndAcceptance)
	}
	return options
}

var (
	acceptAnswer = regexp.MustCompile(`(?i)^accept (\S+)(?: (.+?))??(?: (?:for (\d{1,4}) days|until (\d{4}-\d{2}-\d{2})))?$`)
	changeAnswer = regexp.MustCompile(`(?i)^change(?: the)? (baseline|target) to (\S+)$`)
)

// ParseBenchmarkAnswer reads an answer about a flag. ok is false for a text that
// is none of them, and for a date that is not one or has passed.
func ParseBenchmarkAnswer(text string, now time.Time) (a BenchmarkAnswer, ok bool) {
	text = strings.Join(strings.Fields(text), " ")
	if strings.EqualFold(text, textFileTicket) {
		return BenchmarkAnswer{Kind: AnswerFileTicket}, true
	}
	if strings.EqualFold(text, textEndAcceptance) {
		return BenchmarkAnswer{Kind: AnswerEndAcceptance}, true
	}
	if m := acceptAnswer.FindStringSubmatch(text); m != nil {
		days := AcceptanceDays
		if m[3] != "" {
			days, _ = strconv.Atoi(m[3])
		}
		a = BenchmarkAnswer{Kind: AnswerAccept, Until: now.UTC().AddDate(0, 0, days).Format(day), Unit: m[2]}
		if m[4] != "" {
			a.Until = m[4]
		}
		_, err := time.Parse(day, a.Until)
		a.Value, ok = benchmarkNumber(m[1])
		return a, ok && err == nil && a.Until >= now.UTC().Format(day)
	}
	if m := changeAnswer.FindStringSubmatch(text); m != nil {
		a = BenchmarkAnswer{Kind: AnswerBaseline}
		if strings.EqualFold(m[1], "target") {
			a.Kind = AnswerTarget
		}
		a.Value, ok = benchmarkNumber(m[2])
		return a, ok
	}
	return a, false
}

func benchmarkNumber(text string) (float64, bool) {
	value, err := strconv.ParseFloat(text, 64)
	return value, err == nil && !math.IsNaN(value) && value >= 0 && value <= MaxBenchmarkValue
}

// BenchmarkProposal is a number for a benchmark that a decision asks to
// approve.
type BenchmarkProposal struct {
	Field BenchmarkField `json:"field" openapi:"required" doc:"target, limit or baseline."`
	Value float64        `json:"value" openapi:"required" doc:"The number: in the benchmark's unit, or in percent for a limit."`
	// Method is what a baseline is proposed for: another method measures another thing.
	Method int `json:"method,omitempty" doc:"Set by Hadron on a proposed baseline: the benchmark's method when it was proposed. It is refused when the method has changed since. Leave it out."`
}

// The answers to a proposal. Approve is followed by the number.
const (
	AnswerApprove = "Approve"
	AnswerReject  = "Reject"
)

// GateBenchmarks is what a gate needs of the project's benchmarks before it can
// be approved.
type GateBenchmarks struct {
	Environment string `json:"environment" doc:"The environment gates look at: the project setting benchmark_environment."`
	Version     string `json:"version,omitempty" doc:"The version being approved: that of the lane's last succeeded deploy to the environment, or else the one given at the submission. Left out when neither names one."`
	// Missing must be empty to approve, or the owner says why it need not be.
	Missing []GateBenchmarkMissing `json:"missing" doc:"The active benchmarks that no run there measured on this version, or on one that was deployed there after it. Approving with any takes without_results. One that has only been measured in other environments is not among them, unless that is so of all."`
	// Flagged must be empty to approve.
	Flagged []GateBenchmarkFlag `json:"flagged" doc:"The benchmarks that are worse or over target there and not accepted; one that has no results there counts in every environment it has some in. The gate cannot be approved while there is one."`
}

// GateBenchmarkMissing is a benchmark with no result for what a gate approves.
type GateBenchmarkMissing struct {
	DisplayID string `json:"display_id"`
	Name      string `json:"name"`
	Error     string `json:"error,omitempty" doc:"Why it could not be measured on this version. Left out when no run tried."`
}

// GateBenchmarkFlag is a benchmark that keeps a gate from being approved.
type GateBenchmarkFlag struct {
	DisplayID       string `json:"display_id"`
	Name            string `json:"name"`
	Environment     string `json:"environment" doc:"Where it is so."`
	Worse           bool   `json:"worse"`
	OverTarget      bool   `json:"over_target"`
	DecisionKey     string `json:"decision_key,omitempty" doc:"The decision to answer. Left out when Hadron has not asked yet: the next run there, or a change to the benchmark, asks."`
	TicketDisplayID string `json:"ticket_display_id,omitempty"`
}
