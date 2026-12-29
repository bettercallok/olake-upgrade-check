package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
)

type options struct {
	driver, from, to, state, available, selected, columns, format string
	historyUnknown                                                bool
}

func number(n *int) string {
	if n == nil {
		return "?"
	}
	return strconv.Itoa(*n)
}

func report(w io.Writer, rows []result) error {
	for _, r := range rows {
		var keys []string
		for _, e := range r.Key {
			keys = append(keys, fmt.Sprintf("%s %s (%s)", e.Column, e.Type, e.Source))
		}
		if len(keys) == 0 {
			keys = []string{"?"}
		}
		if _, err := fmt.Fprintf(w, "%s.%s  %s\n  state=%s  pending=%s  key=%s\n  %s\n", r.Namespace, r.Name, r.Status, number(r.Version), number(r.Pending), strings.Join(keys, ", "), r.Reason); err != nil {
			return err
		}
	}
	_, err := fmt.Fprintln(w, rule, notes)
	return err
}

func run(args []string, out, stderr io.Writer) int {
	var o options
	f := flag.NewFlagSet("olake-upgrade-check", flag.ContinueOnError)
	f.SetOutput(stderr)
	f.StringVar(&o.driver, "driver", "", "source connector (mysql)")
	f.StringVar(&o.from, "from", "", "release that wrote the pending chunks, or unknown")
	f.StringVar(&o.to, "to", "", "upgrade target (v1.3.1)")
	f.StringVar(&o.state, "state", "", "saved state.json")
	f.StringVar(&o.available, "available-streams", "", "available_streams.json")
	f.StringVar(&o.selected, "selected-streams", "", "selected_streams.json")
	f.StringVar(&o.columns, "mysql-columns", "", "optional information_schema.COLUMNS JSON export")
	f.StringVar(&o.format, "format", "text", "text or json")
	f.BoolVar(&o.historyUnknown, "unknown-history", false, "--from is the deployed version only, chunk writer unknown")
	if err := f.Parse(args); err == flag.ErrHelp {
		return 0
	} else if err != nil {
		return 2
	}
	if f.NArg() != 0 || o.driver == "" || o.from == "" || o.to == "" || o.state == "" || o.available == "" || o.selected == "" || (o.format != "json" && o.format != "text") {
		fmt.Fprintln(stderr, "Expected --driver, --from, --to, --state, --available-streams, --selected-streams and optional --format text|json. See --help.")
		return 2
	}
	o.historyUnknown = o.historyUnknown || o.from == "unknown"
	enc := json.NewEncoder(out)
	enc.SetIndent("", "  ")
	if o.driver != "mysql" || o.to != "v1.3.1" || (!affected.MatchString(o.from) && o.from != "unknown") {
		msg := fmt.Sprintf("Unsupported upgrade path %s %s to %s", o.driver, o.from, o.to)
		if o.format == "json" {
			if err := enc.Encode(map[string]string{"status": "UNSUPPORTED", "reason": msg, "rule_id": rule, "release_notes": notes}); err != nil {
				fmt.Fprintln(stderr, err)
				return 2
			}
		} else {
			fmt.Fprintln(out, msg, rule, notes)
		}
		return 3
	}
	j, err := load(o)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	rows, code := j.evaluate(o.historyUnknown)
	if o.format == "json" {
		err = enc.Encode(rows)
	} else {
		err = report(out, rows)
	}
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	return code
}

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }
