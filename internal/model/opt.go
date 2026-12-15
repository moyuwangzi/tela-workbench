// Package model holds the records the workbench keeps: jobs (takes), and the JSON helpers they need.
package model

import (
	"bytes"
	"encoding/json"
)

var null = []byte("null")

// OptStr is a string whose zero value is written as null (a job's parent, project, shot, slot).
type OptStr string

func (s OptStr) MarshalJSON() ([]byte, error) {
	if s == "" {
		return null, nil
	}
	return json.Marshal(string(s))
}

func (s *OptStr) UnmarshalJSON(b []byte) error {
	if bytes.Equal(b, null) {
		*s = ""
		return nil
	}
	var v string
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	*s = OptStr(v)
	return nil
}

// OptInt is an int whose zero value is written as null (sizes not known yet).
type OptInt int

func (n OptInt) MarshalJSON() ([]byte, error) {
	if n == 0 {
		return null, nil
	}
	return json.Marshal(int(n))
}

func (n *OptInt) UnmarshalJSON(b []byte) error {
	if bytes.Equal(b, null) {
		*n = 0
		return nil
	}
	var f float64
	if err := json.Unmarshal(b, &f); err != nil {
		return err
	}
	*n = OptInt(f)
	return nil
}

// OptFloat is a float whose zero value is written as null (durations, start / finish times).
type OptFloat float64

func (f OptFloat) MarshalJSON() ([]byte, error) {
	if f == 0 {
		return null, nil
	}
	return json.Marshal(float64(f))
}

func (f *OptFloat) UnmarshalJSON(b []byte) error {
	if bytes.Equal(b, null) {
		*f = 0
		return nil
	}
	var v float64
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	*f = OptFloat(v)
	return nil
}
