package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	"github.com/moyuwangzi/tela-workbench/internal/model"
)

const jobCols = `doc, status, starred, cancel`

func scanJob(sc interface{ Scan(...any) error }) (*model.Job, error) {
	var doc, status string
	var starred, cancel bool
	if err := sc.Scan(&doc, &status, &starred, &cancel); err != nil {
		return nil, err
	}
	var j model.Job
	if err := json.Unmarshal([]byte(doc), &j); err != nil {
		return nil, err
	}
	// the columns are the truth for what the other process may have changed
	j.Status, j.Starred, j.CancelRequested = status, starred, cancel
	if j.Params == nil {
		j.Params = model.Params{}
	}
	return &j, nil
}

func queryJobs(q interface {
	Query(string, ...any) (*sql.Rows, error)
}, query string, args ...any) ([]*model.Job, error) {
	rows, err := q.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*model.Job
	for rows.Next() {
		j, err := scanJob(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, j)
	}
	return out, rows.Err()
}

// InsertJob adds a new job.
func (d *DB) InsertJob(j *model.Job) error {
	doc, err := marshal(j)
	if err != nil {
		return err
	}
	_, err = d.sql.Exec(`INSERT INTO jobs(id, created, status, kind, project, shot, starred, cancel, doc)
		VALUES(?, ?, ?, ?, ?, ?, ?, 0, ?)`, j.ID, j.Created, j.Status, j.Kind, nullable(string(j.Project)),
		nullable(string(j.Shot)), j.Starred, doc)
	return err
}

// InsertJobs adds several jobs in one transaction (a film import).
func (d *DB) InsertJobs(js []*model.Job) error {
	return d.tx(func(tx *sql.Tx) error {
		for _, j := range js {
			doc, err := marshal(j)
			if err != nil {
				return err
			}
			if _, err := tx.Exec(`INSERT INTO jobs(id, created, status, kind, project, shot, starred, cancel, doc)
				VALUES(?, ?, ?, ?, ?, ?, ?, 0, ?)`, j.ID, j.Created, j.Status, j.Kind, nullable(string(j.Project)),
				nullable(string(j.Shot)), j.Starred, doc); err != nil {
				return err
			}
		}
		return nil
	})
}

func nullable(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// SaveJob writes a job's document and status. It never touches starred / cancel, and it does nothing for a
// job deleted in the meantime.
func (d *DB) SaveJob(j *model.Job) error {
	doc, err := marshal(j)
	if err != nil {
		return err
	}
	_, err = d.sql.Exec(`UPDATE jobs SET status = ?, kind = ?, project = ?, shot = ?, doc = ? WHERE id = ?`,
		j.Status, j.Kind, nullable(string(j.Project)), nullable(string(j.Shot)), doc, j.ID)
	return err
}

// GetJob reads one job (ErrNotFound when there is none).
func (d *DB) GetJob(id string) (*model.Job, error) {
	j, err := scanJob(d.sql.QueryRow(`SELECT `+jobCols+` FROM jobs WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return j, err
}

// ListJobs gives the newest jobs first, of one project or ("" ) of all.
func (d *DB) ListJobs(project string, limit int) ([]*model.Job, error) {
	if limit <= 0 {
		limit = 300
	}
	if project != "" {
		return queryJobs(d.sql, `SELECT `+jobCols+` FROM jobs WHERE project = ? ORDER BY created DESC, rowid LIMIT ?`, project, limit)
	}
	return queryJobs(d.sql, `SELECT `+jobCols+` FROM jobs ORDER BY created DESC, rowid LIMIT ?`, limit)
}

// JobsWithStatus gives the jobs in the given states, oldest first.
func (d *DB) JobsWithStatus(statuses ...string) ([]*model.Job, error) {
	marks := strings.TrimSuffix(strings.Repeat("?,", len(statuses)), ",")
	args := make([]any, len(statuses))
	for i, s := range statuses {
		args[i] = s
	}
	return queryJobs(d.sql, `SELECT `+jobCols+` FROM jobs WHERE status IN (`+marks+`) ORDER BY created, rowid`, args...)
}

// AllJobs gives every job, oldest first.
func (d *DB) AllJobs() ([]*model.Job, error) {
	return queryJobs(d.sql, `SELECT `+jobCols+` FROM jobs ORDER BY created, rowid`)
}

// CountActive counts queued and running jobs.
func (d *DB) CountActive() (int, error) {
	var n int
	err := d.sql.QueryRow(`SELECT COUNT(*) FROM jobs WHERE status IN ('queued', 'running')`).Scan(&n)
	return n, err
}

// Claim marks a queued job as running; false when it is no longer queued (cancelled meanwhile).
func (d *DB) Claim(j *model.Job) (bool, error) {
	doc, err := marshal(j)
	if err != nil {
		return false, err
	}
	res, err := d.sql.Exec(`UPDATE jobs SET status = 'running', doc = ? WHERE id = ? AND status = 'queued'`, doc, j.ID)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n == 1, nil
}

// ToggleStar flips a job's star and returns the job.
func (d *DB) ToggleStar(id string) (*model.Job, error) {
	res, err := d.sql.Exec(`UPDATE jobs SET starred = 1 - starred WHERE id = ?`, id)
	if err != nil {
		return nil, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil, ErrNotFound
	}
	return d.GetJob(id)
}

// Cancel stops a job: a queued one is marked cancelled at once (by the given change), a running one gets
// the cancel flag, which the runner checks.
func (d *DB) Cancel(id string, cancelQueued func(*model.Job)) (*model.Job, error) {
	err := d.tx(func(tx *sql.Tx) error {
		j, err := scanJob(tx.QueryRow(`SELECT `+jobCols+` FROM jobs WHERE id = ?`, id))
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		switch j.Status {
		case model.Queued:
			cancelQueued(j)
			doc, err := marshal(j)
			if err != nil {
				return err
			}
			_, err = tx.Exec(`UPDATE jobs SET status = ?, doc = ? WHERE id = ?`, j.Status, doc, id)
			return err
		case model.Running:
			_, err = tx.Exec(`UPDATE jobs SET cancel = 1 WHERE id = ?`, id)
			return err
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return d.GetJob(id)
}

// ClearCancel drops the cancel flag (once the runner has acted on it).
func (d *DB) ClearCancel(id string) error {
	_, err := d.sql.Exec(`UPDATE jobs SET cancel = 0 WHERE id = ?`, id)
	return err
}

// CancelRequested reads the cancel flag of one job (cheap: the runner polls it while rendering).
func (d *DB) CancelRequested(id string) bool {
	var c bool
	if err := d.sql.QueryRow(`SELECT cancel FROM jobs WHERE id = ?`, id).Scan(&c); err != nil {
		return errors.Is(err, sql.ErrNoRows) // a deleted job: stop
	}
	return c
}

// DeleteJob removes a job's record.
func (d *DB) DeleteJob(id string) error {
	_, err := d.sql.Exec(`DELETE FROM jobs WHERE id = ?`, id)
	return err
}

// UpdateJob reads, changes and saves one job in a transaction (for changes the web process makes to a
// finished job, such as caching the size of an edit's source picture).
func (d *DB) UpdateJob(id string, change func(*model.Job) error) (*model.Job, error) {
	var out *model.Job
	err := d.tx(func(tx *sql.Tx) error {
		j, err := scanJob(tx.QueryRow(`SELECT `+jobCols+` FROM jobs WHERE id = ?`, id))
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if err := change(j); err != nil {
			return err
		}
		doc, err := marshal(j)
		if err != nil {
			return err
		}
		_, err = tx.Exec(`UPDATE jobs SET status = ?, doc = ? WHERE id = ?`, j.Status, doc, id)
		out = j
		return err
	})
	return out, err
}
