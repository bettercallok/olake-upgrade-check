package main

import (
	"encoding/json"
	"regexp"
	"sort"
	"strings"
)

const (
	rule    = "MYSQL_BINARY_BACKFILL_V131"
	notes   = "https://github.com/datazip-inc/olake-go/releases/tag/v1.3.1"
	action  = "ACTION_REQUIRED"
	clear   = "NO_MATCH"
	unknown = "UNKNOWN"
)

var affected = regexp.MustCompile(`^v(0\.12\.[23]|1\.0\.[0-2]|1\.1\.[0-2]|1\.2\.[0-7]|1\.3\.0)$`)
var fixed = regexp.MustCompile(`^fixed_binary\([1-9][0-9]*\)$`)
var decimal = regexp.MustCompile(`^decimal\([0-9]+,[0-9]+\)$`)

type evidence struct {
	Column string `json:"column"`
	Type   string `json:"type"`
	Source string `json:"source"`
}

type result struct {
	streamID
	Rule    string     `json:"rule_id"`
	Status  string     `json:"status"`
	Reason  string     `json:"reason"`
	Version *int       `json:"state_version"`
	Pending *int       `json:"pending_chunks"`
	Key     []evidence `json:"effective_key"`
	Link    string     `json:"release_notes"`
}

func (j job) column(id streamID, name string) evidence {
	if t := j.raw[columnID{id, name}]; t != "" {
		return evidence{name, t, "mysql"}
	}
	var types []string
	e := evidence{name, "unknown", "catalog"}
	if json.Unmarshal(j.streams[id].Schema.Properties[name].Types, &types) != nil {
		return e
	}
	var values []string
	for _, t := range types {
		if t != "null" && t != "" {
			values = append(values, strings.ToLower(t))
		}
	}
	if len(values) > 0 {
		e.Type = strings.Join(values, "|")
	}
	return e
}

// OLake's generic binary also represents BLOBs. Only MySQL can disambiguate it.
func (e evidence) classify() string {
	if e.Source == "mysql" {
		switch e.Type {
		case "binary", "varbinary":
			return action
		case "tinyint", "smallint", "mediumint", "int", "bigint", "float", "double", "decimal", "bit", "date", "datetime", "timestamp", "time", "year", "char", "varchar", "tinyblob", "blob", "mediumblob", "longblob", "tinytext", "text", "mediumtext", "longtext", "enum", "set", "json":
			return clear
		}
		return unknown
	}
	if fixed.MatchString(e.Type) || e.Type == "varbinary" {
		return action
	}
	if decimal.MatchString(e.Type) {
		return clear
	}
	switch e.Type {
	case "integer", "integer_small", "number", "number_small", "big_decimal", "boolean", "timestamp", "timestamp_ntz", "timestamp_micro", "timestamp_milli", "timestamp_nano", "date", "float", "double":
		return clear
	}
	return unknown
}

func (j job) check(id streamID, historyUnknown bool) result {
	r := result{streamID: id, Rule: rule, Version: j.version, Pending: j.pending[id], Link: notes, Status: unknown, Key: []evidence{}}
	names := j.streams[id].Primary
	if override := j.selected[id]; override != "" {
		names = []string{override}
	}
	binary, ambiguous := false, false
	for _, name := range names {
		e := j.column(id, name)
		r.Key = append(r.Key, e)
		switch e.classify() {
		case action:
			binary = true
		case unknown:
			ambiguous = true
		}
	}
	switch {
	case r.Pending == nil:
		r.Reason = "Pending chunks are missing or unreadable."
	case *r.Pending == 0:
		r.Status = clear
		r.Reason = "No pending chunks."
	case len(names) == 0:
		r.Reason = "Cannot establish the chunk key."
	case !binary && ambiguous:
		r.Reason = "Chunk key type is ambiguous or missing. Check MySQL DATA_TYPE."
	case !binary:
		r.Status = clear
		r.Reason = "No BINARY or VARBINARY chunk key component."
	case r.Version == nil || *r.Version < 8 || *r.Version > 10:
		r.Reason = "Cannot confirm advisory state version 8–10."
	case historyUnknown:
		r.Reason = "The release that wrote the pending binary chunks is unknown."
	default:
		r.Status = action
		r.Reason = "Pending backfill on BINARY or VARBINARY. Sync this stream again from the start after upgrading."
	}
	return r
}

func (j job) evaluate(historyUnknown bool) ([]result, int) {
	rows := make([]result, 0, len(j.selected))
	code := 0
	for id := range j.selected {
		r := j.check(id, historyUnknown)
		rows = append(rows, r)
		if r.Status == action {
			code = 1
		} else if r.Status == unknown && code == 0 {
			code = 3
		}
	}
	sort.Slice(rows, func(i, k int) bool {
		if rows[i].Namespace != rows[k].Namespace {
			return rows[i].Namespace < rows[k].Namespace
		}
		return rows[i].Name < rows[k].Name
	})
	return rows, code
}
