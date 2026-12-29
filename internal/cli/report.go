package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/umpty/slowproof/internal/judge"
	"github.com/umpty/slowproof/internal/record"
	"github.com/umpty/slowproof/internal/report"
)

var (
	errNoContract     = errors.New("no contract is set")
	errNothing        = errors.New("there are no measurements in that period, so there is nothing to report")
	errNoSuchContract = errors.New("a run belongs to a contract that is not in the database")
	errTwoContracts   = errors.New("the period holds runs of two contracts")
)

const reportUsage = `usage: slowproof report [--from date] [--to date] [-o file] [--csv file] [--lang en|nl|de] [--include-server] [--overwrite] [--db file]

  --from, --to       the first and last day, as 2027-01-31; default the whole record
  -o                 the report as one page that prints well; - is standard output; default report.html
  --csv              also write every measurement as a table
  --lang             the language of the report: en, nl or de
  --include-server   name the host of the test server in the report and the table
  --overwrite        replace a file that exists
  --db               the database file

The report holds no public address, Wi-Fi name, computer name, user name, place or account, and says
what it holds. A report covers one contract; it cannot cover a change of contract.
Exit codes: 0 success, 1 failure, 2 wrong usage.

Example: slowproof report --from 2027-01-01 -o report.html --csv all.csv
`

type reportOptions struct {
	from          string
	to            string
	output        string
	table         string
	lang          string
	includeServer bool
	overwrite     bool
	path          string
}

func reportCommand(ctx context.Context, arguments []string, env *Environment) error {
	set := flags("report")
	chosen := &reportOptions{}
	set.StringVar(&chosen.from, "from", "", "")
	set.StringVar(&chosen.to, "to", "", "")
	set.StringVar(&chosen.output, "o", "report.html", "")
	set.StringVar(&chosen.table, "csv", "", "")
	set.StringVar(&chosen.lang, "lang", "en", "")
	set.BoolVar(&chosen.includeServer, "include-server", false, "")
	set.BoolVar(&chosen.overwrite, "overwrite", false, "")
	set.StringVar(&chosen.path, "db", "", "")

	if err := parse(set, arguments, reportUsage, env); err != nil {
		return err
	}

	if err := chosen.check(); err != nil {
		return err
	}

	opened, err := openStore(ctx, chosen.path, env)
	if err != nil {
		return err
	}

	return closeAfter(opened, func() error {
		all, err := opened.Runs(ctx, "", "")
		if err != nil {
			return fmt.Errorf("reading the runs: %w", err)
		}

		runs, rest := splitPeriod(all, chosen.from, chosen.to)

		contracts, err := opened.Contracts(ctx)
		if err != nil {
			return fmt.Errorf("reading the contracts: %w", err)
		}

		current, err := oneContract(runs, contracts)
		if err != nil {
			return err
		}

		summary := judge.Summarize(runs, current)
		summary.Outside = judge.OutsideOf(rest, contracts)
		options := &report.Options{Lang: chosen.lang, IncludeServer: chosen.includeServer, Version: env.Version, Generated: env.Clock.Now()}

		var page, rows bytes.Buffer

		if err := report.HTML(&page, &summary, runs, options); err != nil {
			return fmt.Errorf("making the report: %w", err)
		}

		if chosen.table != "" {
			if err := report.CSV(&rows, runs, contracts, options); err != nil {
				return fmt.Errorf("making the table: %w", err)
			}
		}

		return deliver(env, &summary, runs, options, &outputs{page: page.Bytes(), pagePath: chosen.output, rows: rows.Bytes(), rowsPath: chosen.table, replace: chosen.overwrite})
	}())
}

func (chosen *reportOptions) check() error {
	if err := checkDate("--from", chosen.from); err != nil {
		return err
	}

	if err := checkDate("--to", chosen.to); err != nil {
		return err
	}

	return chosen.checkRest()
}

func (chosen *reportOptions) checkRest() error {
	switch {
	case chosen.from != "" && chosen.to != "" && chosen.from > chosen.to:
		return usageError("--from is after --to")
	case !slices.Contains(report.Languages(), chosen.lang):
		return usageError("--lang is one of %v", report.Languages())
	case chosen.output == "" || (chosen.table != "" && chosen.table == chosen.output):
		return usageError("-o and --csv need two different files")
	default:
		return nil
	}
}

func checkDate(name, value string) error {
	if value == "" {
		return nil
	}

	if _, err := time.Parse(time.DateOnly, value); err != nil {
		return usageError("%s must be a date such as 2027-01-31, not %q", name, sanitize(value))
	}

	return nil
}

// splitPeriod separates the runs of the days from first to last, both included, from the rest of the record.
func splitPeriod(all []record.Run, first, last string) (inside, outside []record.Run) {
	for index := range all {
		day := all[index].Day
		if (first == "" || day >= first) && (last == "" || day <= last) {
			inside = append(inside, all[index])
		} else {
			outside = append(outside, all[index])
		}
	}

	return inside, outside
}

// oneContract finds the contract that all runs were made under.
func oneContract(runs []record.Run, contracts map[int64]*record.Contract) (*record.Contract, error) {
	if len(runs) == 0 {
		return nil, errNothing
	}

	var found *record.Contract

	for index := range runs {
		current := contracts[runs[index].ContractID]
		if current == nil {
			return nil, fmt.Errorf("%w: run %d", errNoSuchContract, runs[index].ID)
		}

		if found != nil && found.ID != current.ID {
			return nil, fmt.Errorf("%w (%d and %d); choose --from and --to inside one of them", errTwoContracts, found.ID, current.ID)
		}

		found = current
	}

	return found, nil
}

type outputs struct {
	page     []byte
	pagePath string
	rows     []byte
	rowsPath string
	replace  bool
}

func deliver(env *Environment, summary *judge.Summary, runs []record.Run, options *report.Options, files *outputs) error {
	toTerminal := env.Stdout

	if files.pagePath == "-" {
		toTerminal = env.Stderr
	}

	for _, line := range report.Lines(summary, runs, options) {
		outln(toTerminal, line)
	}

	place := writeNew
	if files.replace {
		place = writeReplace
	}

	if files.pagePath == "-" {
		if _, err := env.Stdout.Write(files.page); err != nil {
			return fmt.Errorf("writing the report: %w", err)
		}
	} else if err := writeFile(files.pagePath, files.page, place); err != nil {
		return err
	}

	if files.rowsPath != "" {
		if err := writeFile(files.rowsPath, files.rows, place); err != nil {
			return err
		}
	}

	for _, line := range report.ContentLines(options) {
		outln(toTerminal, line)
	}

	return nil
}

// writeFile writes beside the final name and then puts the file in place, so that a stop leaves no half file.
func writeFile(path string, data []byte, place func(from, to string) error) error {
	temporary, err := os.CreateTemp(filepath.Dir(path), ".slowproof-*")
	if err != nil {
		return fmt.Errorf("writing %s: %w", sanitize(path), err)
	}

	name := temporary.Name()

	_, writeErr := temporary.Write(data)
	syncErr := temporary.Sync()
	closeErr := temporary.Close()

	if err := errors.Join(writeErr, syncErr, closeErr); err != nil {
		return errors.Join(fmt.Errorf("writing %s: %w", sanitize(path), err), os.Remove(name))
	}

	if err := place(name, path); err != nil {
		return errors.Join(fmt.Errorf("writing %s: %w", sanitize(path), err), os.Remove(name))
	}

	return nil
}

// writeNew puts the file in place when nothing is there, and fails when something is.
func writeNew(from, to string) error {
	if err := os.Link(from, to); err != nil {
		return fmt.Errorf("%s exists or cannot be made, add --overwrite to replace it: %w", sanitize(to), err)
	}

	if err := os.Remove(from); err != nil {
		return fmt.Errorf("removing the temporary file: %w", err)
	}

	return nil
}

func writeReplace(from, to string) error {
	if err := os.Rename(from, to); err != nil {
		return fmt.Errorf("replacing the file: %w", err)
	}

	return nil
}
