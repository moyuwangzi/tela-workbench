package store

import (
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/moyuwangzi/tela-workbench/internal/model"
)

// GetProject reads one film (ErrNotFound when there is none).
func (d *DB) GetProject(id string) (*model.Project, error) {
	var doc string
	err := d.sql.QueryRow(`SELECT doc FROM projects WHERE id = ?`, id).Scan(&doc)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	var p model.Project
	if err := json.Unmarshal([]byte(doc), &p); err != nil {
		return nil, err
	}
	p.Normalize()
	return &p, nil
}

// PutProject saves a film.
func (d *DB) PutProject(p *model.Project) error {
	p.Normalize()
	doc, err := marshal(p)
	if err != nil {
		return err
	}
	_, err = d.sql.Exec(`INSERT INTO projects(id, updated, doc) VALUES(?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET updated = excluded.updated, doc = excluded.doc`, p.ID, p.Updated, doc)
	return err
}

// ListProjects gives every film, most recently changed first.
func (d *DB) ListProjects() ([]*model.Project, error) {
	rows, err := d.sql.Query(`SELECT doc FROM projects ORDER BY updated DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*model.Project
	for rows.Next() {
		var doc string
		if err := rows.Scan(&doc); err != nil {
			return nil, err
		}
		var p model.Project
		if json.Unmarshal([]byte(doc), &p) == nil {
			p.Normalize()
			out = append(out, &p)
		}
	}
	return out, rows.Err()
}

// DeleteProject removes a film (its takes stay in the job list).
func (d *DB) DeleteProject(id string) error {
	_, err := d.sql.Exec(`DELETE FROM projects WHERE id = ?`, id)
	return err
}

// ------------------------------------------------------------------ library

// Library is every entry by kind, in the user's order.
type Library map[string][]*model.Entry

// GetLibrary reads the whole library.
func (d *DB) GetLibrary() (Library, error) {
	return getLibrary(d.sql)
}

func getLibrary(q interface {
	Query(string, ...any) (*sql.Rows, error)
}) (Library, error) {
	lib := Library{}
	for _, k := range model.LibraryKinds {
		lib[k] = []*model.Entry{}
	}
	rows, err := q.Query(`SELECT kind, doc FROM library ORDER BY kind, pos`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var kind, doc string
		if err := rows.Scan(&kind, &doc); err != nil {
			return nil, err
		}
		var e model.Entry
		if json.Unmarshal([]byte(doc), &e) == nil {
			e.Normalize()
			lib[kind] = append(lib[kind], &e)
		}
	}
	return lib, rows.Err()
}

// UpdateLibrary reads the library, lets change edit it, and writes it back in one transaction.
func (d *DB) UpdateLibrary(change func(Library) error) error {
	return d.tx(func(tx *sql.Tx) error {
		lib, err := getLibrary(tx)
		if err != nil {
			return err
		}
		if err := change(lib); err != nil {
			return err
		}
		if _, err := tx.Exec(`DELETE FROM library`); err != nil {
			return err
		}
		for kind, entries := range lib {
			for i, e := range entries {
				e.Normalize()
				doc, err := marshal(e)
				if err != nil {
					return err
				}
				if _, err := tx.Exec(`INSERT INTO library(id, kind, pos, doc) VALUES(?, ?, ?, ?)`, e.ID, kind, i, doc); err != nil {
					return err
				}
			}
		}
		return nil
	})
}
