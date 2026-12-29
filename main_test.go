package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func invoke(t *testing.T, code int, extra ...string) string {
	t.Helper()
	args := []string{"--driver", "mysql", "--from", "v1.3.0", "--to", "v1.3.1", "--state", "testdata/state.json", "--available-streams", "testdata/available_streams.json", "--selected-streams", "testdata/selected_streams.json", "--format", "json"}
	var out, stderr bytes.Buffer
	if got := run(append(args, extra...), &out, &stderr); got != code {
		t.Fatalf("exit %d, want %d: %s %s", got, code, stderr.String(), out.String())
	}
	if strings.Contains(out.String()+stderr.String(), "0000000000000001") {
		t.Fatal("leaked chunk bound")
	}
	return out.String()
}

func checkRows(t *testing.T, output string, statuses ...string) []result {
	t.Helper()
	var rows []result
	if err := json.Unmarshal([]byte(output), &rows); err != nil {
		t.Fatal(err)
	}
	if len(rows) != len(statuses) {
		t.Fatalf("wrong rows %s", output)
	}
	for i, r := range rows {
		if r.Status != statuses[i] || r.Rule != rule || r.Link != notes || r.Reason == "" {
			t.Fatalf("row %d: %+v", i, r)
		}
	}
	return rows
}

func TestLiveCapture(t *testing.T) {
	rows := checkRows(t, invoke(t, 1), clear, unknown, action)
	r := rows[2]
	if r.Namespace != "inventory" || r.Name != "orders" || *r.Version != 10 || *r.Pending != 1 || r.Key[0].Type != "fixed_binary(16)" {
		t.Fatal(r)
	}
	rows = checkRows(t, invoke(t, 1, "--mysql-columns", "testdata/columns.json"), clear, action, action)
	if rows[1].Key[0].Type != "varbinary" {
		t.Fatal(rows)
	}
	checkRows(t, invoke(t, 0, "--state", "testdata/completed.json"), clear, clear, clear)
	checkRows(t, invoke(t, 3, "--unknown-history"), clear, unknown, unknown)
	checkRows(t, invoke(t, 3, "--from", "unknown"), clear, unknown, unknown)
	if !strings.Contains(invoke(t, 1, "--format", "text"), "inventory.orders  ACTION_REQUIRED") {
		t.Fatal("missing warning")
	}
}

func fixture(t *testing.T, data string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "file.json")
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestKeys(t *testing.T) {
	state := fixture(t, `{"version":8,"streams":[
 {"stream":"orders","namespace":"archive","state":{"chunks":[{"min":null,"max":5}]}},
 {"stream":"orders","namespace":"sales","state":{"chunks":[{"min":"x","max":null}]}}
 ]}`)
	catalog := fixture(t, `{"streams":[
 {"stream":{"namespace":"sales","name":"orders","source_defined_primary_key":["missing","b"],"type_schema":{"properties":{"b":{"type":["null","fixed_binary(5)"]},"n":{"type":["integer"]}}}}},
 {"stream":{"namespace":"archive","name":"orders","source_defined_primary_key":["n"],"type_schema":{"properties":{"n":{"type":["integer"]},"b":{"type":["fixed_binary(8)"]}}}}}
 ]}`)
	for _, tc := range []struct {
		a, b, first, second string
		code                int
	}{
		{"", "", clear, action, 1},
		{"b", "n", action, clear, 1},
		{"", "missing", clear, unknown, 3},
		{"n", "n", clear, clear, 0},
	} {
		sel := fixture(t, `{"selected_streams":{"sales":[{"stream_name":"orders","chunk_column":"`+tc.b+`"}],"archive":[{"stream_name":"orders","chunk_column":"`+tc.a+`"}]}}`)
		rows := checkRows(t, invoke(t, tc.code, "--state", state, "--selected-streams", sel, "--available-streams", catalog, "--from", "v0.12.2"), tc.first, tc.second)
		if rows[0].Namespace != "archive" || rows[1].Namespace != "sales" {
			t.Fatal(rows)
		}
	}
}

func TestChunkEvidence(t *testing.T) {
	for _, data := range []string{`{}`, `null`, `{"chunks":null}`, `{"chunks":"bad"}`, `{"chunks":[{}]}`, `{"chunks":[null]}`} {
		if countChunks([]byte(data)) != nil {
			t.Error(data)
		}
	}
	checkRows(t, invoke(t, 3, "--state", fixture(t, `{"version":10,"streams":[]}`)), unknown, unknown, unknown)
}

func TestInvalid(t *testing.T) {
	for _, flag := range []string{"--state", "--available-streams", "--selected-streams", "--mysql-columns"} {
		for _, data := range []string{"{", "null", "{}"} {
			invoke(t, 2, flag, fixture(t, data))
		}
	}
	invoke(t, 2, "--format", "xml")
	invoke(t, 2, "--state", "testdata/nonexistent")
}

func TestPaths(t *testing.T) {
	for _, v := range []string{"v0.12.2", "v0.12.3", "v1.0.2", "v1.1.1", "v1.2.7", "v1.3.0"} {
		if !affected.MatchString(v) {
			t.Error(v)
		}
	}
	for _, args := range [][]string{{"--from", "v0.12.1"}, {"--from", "v1.3.0-rc1"}, {"--from", "v1.2.8"}, {"--driver", "postgres"}, {"--to", "v1.3.2", "--state", "missing"}} {
		if !strings.Contains(invoke(t, 3, args...), "UNSUPPORTED") {
			t.Error(args)
		}
	}
}
