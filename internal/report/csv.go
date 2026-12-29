package report

import (
	"encoding/csv"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/umpty/slowproof/internal/judge"
	"github.com/umpty/slowproof/internal/record"
)

// Columns the callers of the table look for.
const (
	columnDay        = "day"
	ColumnServerHost = "server_host"
)

// CSVHeader names the columns of the table with every measurement.
func CSVHeader() []string {
	return []string{
		"time", "planned_time", columnDay, "origin", "state", "group", "set_aside_reasons", "cause", "download_mbit", "upload_mbit",
		"download_bytes", "upload_bytes", "data_bytes", "rtt_ms", "seconds", "connections", "server_kind", ColumnServerHost,
		"link", "link_mbit", "cpu_before_percent", "cpu_during_percent", "idle_rx_mbit", "idle_tx_mbit", "idle_after_rx_mbit", "idle_after_tx_mbit",
		"foreign_down_mbit", "foreign_up_mbit", "own_down_bytes", "own_up_bytes", "server_private", "contract",
	}
}

// CSV writes every run, whatever group it is in, one line each.
func CSV(out io.Writer, runs []record.Run, contracts map[int64]*record.Contract, options *Options) error {
	writer := csv.NewWriter(out)

	if err := writer.Write(CSVHeader()); err != nil {
		return fmt.Errorf("writing the table: %w", err)
	}

	for index := range runs {
		run := &runs[index]
		verdict := judge.Judge(run, contracts[run.ContractID])

		reasons := make([]string, 0, len(verdict.Reasons))
		for _, reason := range verdict.Reasons {
			reasons = append(reasons, string(reason))
		}

		host := ""
		if options.IncludeServer {
			host = safeCell(run.ServerHost)
		}

		around := run.Around
		fields := []string{
			run.At.Format(time.RFC3339), plannedText(run), run.Day, string(run.Origin), string(run.State), string(verdict.Group),
			strings.Join(reasons, " "), run.Reason, speed(run.DownBps, run.State), speed(run.UpBps, run.State),
			number(run.DownBytes), number(run.UpBytes), number(run.DataBytes), decimal(run.RTTMillis), number(int64(run.Seconds)),
			number(int64(run.Connections)), run.ServerKind, host, string(around.Link), unknownInt(int64(around.LinkMbit)),
			decimal(around.CPUBefore), decimal(around.CPUDuring), rate(around.IdleRx), rate(around.IdleTx), rate(around.IdleAfterRx), rate(around.IdleAfterTx),
			rate(around.ForeignDown), rate(around.ForeignUp), unknownInt(around.OwnDown), unknownInt(around.OwnUp), strconv.FormatBool(around.ServerPrivate), number(run.ContractID),
		}

		if err := writer.Write(fields); err != nil {
			return fmt.Errorf("writing the table: %w", err)
		}
	}

	writer.Flush()

	if err := writer.Error(); err != nil {
		return fmt.Errorf("writing the table: %w", err)
	}

	return nil
}

func number(value int64) string {
	return strconv.FormatInt(value, 10)
}

func decimal(value float64) string {
	if value < 0 {
		return ""
	}

	return strconv.FormatFloat(value, 'f', 1, 64)
}

func unknownInt(value int64) string {
	if value <= 0 {
		return ""
	}

	return number(value)
}

func speed(bps int64, state record.State) string {
	if bps <= 0 && state != record.StateDone {
		return ""
	}

	return strconv.FormatFloat(float64(bps)/1_000_000, 'f', 2, 64)
}

func rate(bps int64) string {
	if bps < 0 {
		return ""
	}

	return strconv.FormatFloat(float64(bps)/1_000_000, 'f', 3, 64)
}

// safeCell stops a spreadsheet from running a cell as a formula.
func safeCell(text string) string {
	text = strings.Map(func(character rune) rune {
		if character < ' ' || character == 0x7f {
			return '?'
		}

		return character
	}, text)

	if text != "" && strings.ContainsAny(text[:1], "=+-@") {
		return "'" + text
	}

	return text
}

func plannedText(run *record.Run) string {
	if run.PlannedAt.IsZero() {
		return ""
	}

	return run.PlannedAt.Format(time.RFC3339)
}
