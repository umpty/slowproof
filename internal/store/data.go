package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/umpty/slowproof/internal/record"
)

// Slot is a moment at which a measurement is due.
type Slot struct {
	Day   string
	Index int
	At    time.Time
}

// Slot states.
const (
	SlotPending = "pending"
	SlotTaken   = "taken"
	SlotMissed  = "missed"
)

// SetContract stores a contract and returns its number. The speeds of the newest contract typed again are not a new
// contract: the number of the old one is returned.
func (store *Store) SetContract(ctx context.Context, contract *record.Contract) (int64, error) {
	if newest, err := store.Contract(ctx); err == nil && newest.Down == contract.Down && newest.Up == contract.Up {
		return newest.ID, nil
	}

	result, err := store.db.ExecContext(ctx,
		"INSERT INTO contract (set_at, down_max, down_normal, down_min, up_max, up_normal, up_min) VALUES (?, ?, ?, ?, ?, ?, ?)",
		contract.SetAt.Unix(), contract.Down.Max, contract.Down.Normal, contract.Down.Min,
		contract.Up.Max, contract.Up.Normal, contract.Up.Min)
	if err != nil {
		return 0, fmt.Errorf("storing the contract: %w", err)
	}

	id, err := result.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("storing the contract: %w", err)
	}

	return id, nil
}

const contractColumns = "id, set_at, down_max, down_normal, down_min, up_max, up_normal, up_min"

func scanContract(row interface{ Scan(dest ...any) error }) (*record.Contract, error) {
	var (
		contract record.Contract
		setAt    int64
	)

	err := row.Scan(&contract.ID, &setAt, &contract.Down.Max, &contract.Down.Normal, &contract.Down.Min,
		&contract.Up.Max, &contract.Up.Normal, &contract.Up.Min)
	if err != nil {
		return nil, fmt.Errorf("reading a contract: %w", err)
	}

	contract.SetAt = time.Unix(setAt, 0).UTC()

	return &contract, nil
}

// Contract returns the newest contract.
func (store *Store) Contract(ctx context.Context) (*record.Contract, error) {
	contract, err := scanContract(store.db.QueryRowContext(ctx, "SELECT "+contractColumns+" FROM contract ORDER BY id DESC LIMIT 1"))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNoContract
	}

	return contract, err
}

// Contracts returns every contract by its number.
func (store *Store) Contracts(ctx context.Context) (map[int64]*record.Contract, error) {
	rows, err := store.db.QueryContext(ctx, "SELECT "+contractColumns+" FROM contract")
	if err != nil {
		return nil, fmt.Errorf("reading the contracts: %w", err)
	}

	defer rows.Close() //nolint:errcheck // a read only query, the error of Err is checked below

	found := make(map[int64]*record.Contract)

	for rows.Next() {
		contract, err := scanContract(rows)
		if err != nil {
			return nil, err
		}

		found[contract.ID] = contract
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading the contracts: %w", err)
	}

	return found, nil
}

// PlanDay stores the moments of a day once. A second call for the same day changes nothing.
func (store *Store) PlanDay(ctx context.Context, day string, moments []time.Time) error {
	transaction, err := store.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("planning %s: %w", day, err)
	}

	for index, moment := range moments {
		_, err := transaction.ExecContext(ctx, "INSERT OR IGNORE INTO slot (day, idx, at, state) VALUES (?, ?, ?, ?)",
			day, index, moment.Unix(), SlotPending)
		if err != nil {
			return errors.Join(fmt.Errorf("planning %s: %w", day, err), transaction.Rollback())
		}
	}

	if err := transaction.Commit(); err != nil {
		return fmt.Errorf("planning %s: %w", day, err)
	}

	return nil
}

// DayPlanned tells whether the moments of a day were stored.
func (store *Store) DayPlanned(ctx context.Context, day string) (bool, error) {
	var count int
	if err := store.db.QueryRowContext(ctx, "SELECT count(*) FROM slot WHERE day = ?", day).Scan(&count); err != nil {
		return false, fmt.Errorf("reading the plan of %s: %w", day, err)
	}

	return count > 0, nil
}

// LastPlannedDay returns the newest day that has a plan, or "" when there is none.
func (store *Store) LastPlannedDay(ctx context.Context) (string, error) {
	var day sql.NullString
	if err := store.db.QueryRowContext(ctx, "SELECT max(day) FROM slot").Scan(&day); err != nil {
		return "", fmt.Errorf("reading the plan: %w", err)
	}

	return day.String, nil
}

// PendingSlots returns the slots that are due at or before the moment and not yet taken, oldest first.
func (store *Store) PendingSlots(ctx context.Context, until time.Time) ([]Slot, error) {
	rows, err := store.db.QueryContext(ctx, "SELECT day, idx, at FROM slot WHERE state = ? AND at <= ? ORDER BY at", SlotPending, until.Unix())
	if err != nil {
		return nil, fmt.Errorf("reading the plan: %w", err)
	}

	defer rows.Close() //nolint:errcheck // a read only query, the error of Err is checked below

	var slots []Slot

	for rows.Next() {
		var (
			slot Slot
			at   int64
		)

		if err := rows.Scan(&slot.Day, &slot.Index, &at); err != nil {
			return nil, fmt.Errorf("reading the plan: %w", err)
		}

		slot.At = time.Unix(at, 0)
		slots = append(slots, slot)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading the plan: %w", err)
	}

	return slots, nil
}

// NextSlot returns the first slot after the moment that is still pending.
func (store *Store) NextSlot(ctx context.Context, after time.Time) (next time.Time, found bool, err error) {
	var at sql.NullInt64

	err = store.db.QueryRowContext(ctx, "SELECT min(at) FROM slot WHERE state = ? AND at > ?", SlotPending, after.Unix()).Scan(&at)
	if err != nil {
		return time.Time{}, false, fmt.Errorf("reading the plan: %w", err)
	}

	if !at.Valid {
		return time.Time{}, false, nil
	}

	return time.Unix(at.Int64, 0), true, nil
}

// MarkSlot changes the state of a pending slot and says whether this call was the one that did it.
func (store *Store) MarkSlot(ctx context.Context, slot Slot, state string) (bool, error) {
	result, err := store.db.ExecContext(ctx, "UPDATE slot SET state = ? WHERE day = ? AND idx = ? AND state = ?", state, slot.Day, slot.Index, SlotPending)
	if err != nil {
		return false, fmt.Errorf("marking a slot: %w", err)
	}

	changed, err := result.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("marking a slot: %w", err)
	}

	return changed == 1, nil
}

const runColumns = "id, contract_id, at, planned_at, utc_offset, day, origin, state, reason, detail, server_kind, server_host, connections, seconds, " +
	"down_bps, up_bps, down_bytes, up_bytes, data_bytes, rtt_ms, link, link_mbit, cpu_before, cpu_during, " +
	"idle_rx, idle_tx, idle_after_rx, idle_after_tx, foreign_down, foreign_up, own_down, own_up, server_private, foreign_down_opp, foreign_up_opp"

func planned(run *record.Run) int64 {
	if run.PlannedAt.IsZero() {
		return 0
	}

	return run.PlannedAt.Unix()
}

func runValues(run *record.Run) []any {
	_, offset := run.At.Zone()
	around := run.Around

	return []any{
		run.ContractID, run.At.Unix(), planned(run), offset, run.Day, string(run.Origin), string(run.State), run.Reason, run.Detail,
		run.ServerKind, run.ServerHost, run.Connections, run.Seconds, run.DownBps, run.UpBps, run.DownBytes, run.UpBytes,
		run.DataBytes, run.RTTMillis, string(around.Link), around.LinkMbit, around.CPUBefore, around.CPUDuring,
		around.IdleRx, around.IdleTx, around.IdleAfterRx, around.IdleAfterTx, around.ForeignDown, around.ForeignUp,
		around.OwnDown, around.OwnUp, around.ServerPrivate, around.ForeignDownOpp, around.ForeignUpOpp,
	}
}

// AddRun stores a run and gives it its number.
func (store *Store) AddRun(ctx context.Context, run *record.Run) error {
	result, err := store.db.ExecContext(ctx,
		"INSERT INTO run (contract_id, at, planned_at, utc_offset, day, origin, state, reason, detail, server_kind, server_host, connections, seconds, "+
			"down_bps, up_bps, down_bytes, up_bytes, data_bytes, rtt_ms, link, link_mbit, cpu_before, cpu_during, "+
			"idle_rx, idle_tx, idle_after_rx, idle_after_tx, foreign_down, foreign_up, own_down, own_up, server_private, foreign_down_opp, foreign_up_opp) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
		runValues(run)...)
	if err != nil {
		return fmt.Errorf("storing a run: %w", err)
	}

	if run.ID, err = result.LastInsertId(); err != nil {
		return fmt.Errorf("storing a run: %w", err)
	}

	return nil
}

// UpdateRun stores what became of a run that was added before.
func (store *Store) UpdateRun(ctx context.Context, run *record.Run) error {
	_, err := store.db.ExecContext(ctx,
		"UPDATE run SET contract_id = ?, at = ?, planned_at = ?, utc_offset = ?, day = ?, origin = ?, state = ?, reason = ?, detail = ?, server_kind = ?, "+
			"server_host = ?, connections = ?, seconds = ?, down_bps = ?, up_bps = ?, down_bytes = ?, up_bytes = ?, data_bytes = ?, "+
			"rtt_ms = ?, link = ?, link_mbit = ?, cpu_before = ?, cpu_during = ?, idle_rx = ?, idle_tx = ?, idle_after_rx = ?, idle_after_tx = ?, foreign_down = ?, foreign_up = ?, own_down = ?, own_up = ?, server_private = ?, foreign_down_opp = ?, foreign_up_opp = ? "+
			"WHERE id = ?",
		append(runValues(run), run.ID)...)
	if err != nil {
		return fmt.Errorf("storing a run: %w", err)
	}

	return nil
}

// FailStale turns runs that began before the moment and never finished into runs that were not measured: the
// program was stopped by this computer, which says nothing about the line.
func (store *Store) FailStale(ctx context.Context, before time.Time) (int64, error) {
	result, err := store.db.ExecContext(ctx, "UPDATE run SET state = ?, reason = ?, detail = ? WHERE state = ? AND at < ?",
		string(record.StateNotMeasured), record.ReasonInterrupted, "the program was stopped during the run", string(record.StateRunning), before.Unix())
	if err != nil {
		return 0, fmt.Errorf("closing runs that never finished: %w", err)
	}

	changed, err := result.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("closing runs that never finished: %w", err)
	}

	return changed, nil
}

// Runs returns the runs of the days from first to last, both included, oldest first. An empty bound is open.
func (store *Store) Runs(ctx context.Context, first, last string) ([]record.Run, error) {
	query := "SELECT " + runColumns + " FROM run WHERE (? = '' OR day >= ?) AND (? = '' OR day <= ?) ORDER BY at, id"

	rows, err := store.db.QueryContext(ctx, query, first, first, last, last)
	if err != nil {
		return nil, fmt.Errorf("reading the runs: %w", err)
	}

	defer rows.Close() //nolint:errcheck // a read only query, the error of Err is checked below

	var runs []record.Run

	for rows.Next() {
		var (
			run               record.Run
			at, offset, plan  int64
			origin, state, ln string
		)

		err := rows.Scan(&run.ID, &run.ContractID, &at, &plan, &offset, &run.Day, &origin, &state, &run.Reason, &run.Detail,
			&run.ServerKind, &run.ServerHost, &run.Connections, &run.Seconds, &run.DownBps, &run.UpBps, &run.DownBytes,
			&run.UpBytes, &run.DataBytes, &run.RTTMillis, &ln, &run.Around.LinkMbit, &run.Around.CPUBefore,
			&run.Around.CPUDuring, &run.Around.IdleRx, &run.Around.IdleTx, &run.Around.IdleAfterRx, &run.Around.IdleAfterTx, &run.Around.ForeignDown, &run.Around.ForeignUp,
			&run.Around.OwnDown, &run.Around.OwnUp, &run.Around.ServerPrivate, &run.Around.ForeignDownOpp, &run.Around.ForeignUpOpp)
		if err != nil {
			return nil, fmt.Errorf("reading the runs: %w", err)
		}

		run.At = time.Unix(at, 0).In(Zone(int(offset)))

		if plan != 0 {
			run.PlannedAt = time.Unix(plan, 0).In(Zone(int(offset)))
		}

		run.Origin, run.State, run.Around.Link = record.Origin(origin), record.State(state), record.Link(ln)
		runs = append(runs, run)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading the runs: %w", err)
	}

	return runs, nil
}

// DataUsed adds up the data of the runs whose day starts with the prefix, such as 2027-03 for a month.
func (store *Store) DataUsed(ctx context.Context, prefix string) (int64, error) {
	var used sql.NullInt64

	err := store.db.QueryRowContext(ctx, "SELECT sum(data_bytes) FROM run WHERE substr(day, 1, ?) = ?", len(prefix), prefix).Scan(&used)
	if err != nil {
		return 0, fmt.Errorf("adding up the data used: %w", err)
	}

	return used.Int64, nil
}

// CountDay counts the runs of a day, planned and asked for.
func (store *Store) CountDay(ctx context.Context, day string) (int, error) {
	var count int
	if err := store.db.QueryRowContext(ctx, "SELECT count(*) FROM run WHERE day = ? AND state != ?", day, string(record.StateNotMeasured)).Scan(&count); err != nil {
		return 0, fmt.Errorf("counting the runs of %s: %w", day, err)
	}

	return count, nil
}
