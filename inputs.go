package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
)

type streamID struct {
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
}

type checkpoint struct {
	Version *int `json:"version"`
	Streams []struct {
		Namespace string          `json:"namespace"`
		Stream    string          `json:"stream"`
		State     json.RawMessage `json:"state"`
	} `json:"streams"`
}

type stream struct {
	streamID
	Primary []string `json:"source_defined_primary_key"`
	Schema  struct {
		Properties map[string]struct {
			Types json.RawMessage `json:"type"`
		} `json:"properties"`
	} `json:"type_schema"`
}

type catalog struct {
	Streams []struct {
		Stream stream `json:"stream"`
	} `json:"streams"`
}

type selection struct {
	Selected map[string][]struct {
		Name     string `json:"stream_name"`
		Override string `json:"chunk_column"`
	} `json:"selected_streams"`
}

type columnRow struct {
	Schema string `json:"TABLE_SCHEMA"`
	Table  string `json:"TABLE_NAME"`
	Column string `json:"COLUMN_NAME"`
	Type   string `json:"DATA_TYPE"`
}

type columnID struct {
	streamID
	column string
}

type job struct {
	version  *int
	pending  map[streamID]*int
	streams  map[streamID]stream
	selected map[streamID]string
	raw      map[columnID]string
}

func readJSON(path string, dest any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if err = json.Unmarshal(data, dest); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return nil
}

// Bounds can be null. Only inspect the envelope, never decode or print their values.
func countChunks(data json.RawMessage) *int {
	var state struct {
		Chunks []struct{ Min, Max json.RawMessage } `json:"chunks"`
	}
	if json.Unmarshal(data, &state) != nil || state.Chunks == nil {
		return nil
	}
	for _, chunk := range state.Chunks {
		if chunk.Min == nil || chunk.Max == nil {
			return nil
		}
	}
	n := len(state.Chunks)
	return &n
}

func insert[T any](m map[streamID]T, id streamID, value T, file string) error {
	if id.Namespace == "" || id.Name == "" {
		return fmt.Errorf("%s: missing namespace or stream name", file)
	}
	if _, ok := m[id]; ok {
		return fmt.Errorf("%s: duplicate stream %s.%s", file, id.Namespace, id.Name)
	}
	m[id] = value
	return nil
}

func load(o options) (job, error) {
	j := job{pending: make(map[streamID]*int), streams: make(map[streamID]stream), selected: make(map[streamID]string), raw: make(map[columnID]string)}
	var state checkpoint
	var available catalog
	var selected selection
	if err := readJSON(o.state, &state); err != nil {
		return j, err
	}
	if err := readJSON(o.available, &available); err != nil {
		return j, err
	}
	if err := readJSON(o.selected, &selected); err != nil {
		return j, err
	}
	if state.Streams == nil && state.Version == nil {
		return j, fmt.Errorf("%s: expected OLake state with streams or version", o.state)
	}
	if available.Streams == nil {
		return j, fmt.Errorf("%s: missing streams array", o.available)
	}
	j.version = state.Version
	for _, s := range state.Streams {
		if err := insert(j.pending, streamID{s.Namespace, s.Stream}, countChunks(s.State), o.state); err != nil {
			return j, err
		}
	}
	for _, s := range available.Streams {
		if err := insert(j.streams, s.Stream.streamID, s.Stream, o.available); err != nil {
			return j, err
		}
	}
	for ns, list := range selected.Selected {
		for _, s := range list {
			if err := insert(j.selected, streamID{ns, s.Name}, s.Override, o.selected); err != nil {
				return j, err
			}
		}
	}
	if len(j.selected) == 0 {
		return j, fmt.Errorf("%s: expected nonempty selected_streams", o.selected)
	}
	if o.columns != "" {
		var rows []columnRow
		if err := readJSON(o.columns, &rows); err != nil {
			return j, err
		}
		if rows == nil {
			return j, fmt.Errorf("%s: expected array of columns", o.columns)
		}
		for i, row := range rows {
			key := columnID{streamID{row.Schema, row.Table}, row.Column}
			if row.Schema == "" || row.Table == "" || row.Column == "" || strings.TrimSpace(row.Type) == "" || j.raw[key] != "" {
				return j, fmt.Errorf("%s: incomplete or duplicate column at row %d", o.columns, i+1)
			}
			j.raw[key] = strings.ToLower(strings.TrimSpace(row.Type))
		}
	}
	return j, nil
}
