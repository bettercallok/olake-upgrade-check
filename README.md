# olake-upgrade-check

Check a saved MySQL job before upgrading to OLake v1.3.1. The CLI reads local JSON only. It never connects to MySQL, changes state, or restarts streams.

## Try the captured job

With Go 1.22+ and no other dependencies, run `./demo.sh`. The expected exit code is **1**. Replay the [recording](demo.cast) with `asciinema play demo.cast`.

| Stream | Result | Evidence from the checkpoint and catalog |
| --- | --- | --- |
| inventory.customers | NO_MATCH | One chunk pending on an integer key |
| inventory.events | UNKNOWN | One chunk pending, but OLake's `binary` can mean VARBINARY or a BLOB type |
| inventory.orders | ACTION_REQUIRED | One chunk pending on `fixed_binary(16)`. Sync this stream from the start after upgrading. |

Run `./demo.sh --mysql-columns testdata/columns.json` to confirm that events uses VARBINARY and also requires a restart. Run `./demo.sh --state testdata/completed.json` for an all-clear result on this advisory.

## Check your files

```sh
go test ./...
go build -o olake-upgrade-check .
./olake-upgrade-check --driver mysql --from v1.3.0 --to v1.3.1 \
  --state ./state.json \
  --available-streams ./available_streams.json \
  --selected-streams ./selected_streams.json
```

**Use the release that wrote the pending chunks for `--from`.** If you only know the deployed release after a version change, add `--unknown-history` or use `--from unknown`. A pending binary backfill will then be inconclusive. The [encoding fix](https://github.com/datazip-inc/olake-go/pull/1608) did not introduce a distinct state version. Use the selection and schema from the time of the backfill. Later changes to the key or column definitions cannot be detected from chunk counts.

Add `--format json` for a sorted array with a rule ID, reason, release link and evidence per selected stream. Unknown counts and versions are null. Unsupported paths produce a single JSON object with status `UNSUPPORTED`. Invalid input diagnostics go to stderr. Use the built executable for CI so the shell receives its exit code.

| Exit | Meaning |
| --- | --- |
| 0 | All selected streams returned NO_MATCH for this rule |
| 1 | At least one ACTION_REQUIRED, even if others are UNKNOWN |
| 2 | Invalid arguments, file or JSON structure, or I/O error |
| 3 | Unsupported path, or UNKNOWN with no confirmed action |

## How the rule works

[OLake's v1.3.1 release notes](https://github.com/datazip-inc/olake-go/releases/tag/v1.3.1) describe incompatible text bounds for MySQL binary keys. Resuming can fail or silently skip and repeat rows. `MYSQL_BINARY_BACKFILL_V131` covers stable sources v0.12.2–v0.12.3, v1.0.0–v1.0.2, v1.1.0–v1.1.2, v1.2.0–v1.2.7 and v1.3.0, targeting v1.3.1 only.

1. Join `selected_streams[namespace][].stream_name` to state and catalog by exact namespace and name. Inspect `streams[].state.chunks`. An empty array rules out an interrupted backfill. Missing or unreadable chunks give UNKNOWN. Bounds never appear in the report.
2. Use the selected [chunk_column override](https://github.com/datazip-inc/olake-go/blob/v1.3.0/drivers/mysql/internal/backfill.go#L135-L138) when present. Otherwise inspect every `streams[].stream.source_defined_primary_key` column in `type_schema.properties`.
3. With pending chunks, a confirmed BINARY or VARBINARY component is sufficient for action at state versions 8–10 with known affected history. Other or absent versions give UNKNOWN for that case. Unresolved key types also give UNKNOWN unless another component confirms the match. Known nonbinary keys give NO_MATCH.

### Optional MySQL type evidence

OLake's [type mapping](https://github.com/datazip-inc/olake-go/blob/v1.3.0/drivers/mysql/internal/datatype_conversion.go) can lose information. For ambiguous types, supply `--mysql-columns columns.json`. Matching rows take precedence over catalog types. Export the following query result as a JSON array of row objects like [columns.json](testdata/columns.json), adjusting the schema as needed.

```sql
SELECT TABLE_SCHEMA, TABLE_NAME, COLUMN_NAME, DATA_TYPE
FROM information_schema.COLUMNS
WHERE TABLE_SCHEMA = 'inventory';
```

## Fixture provenance

The [fixtures](testdata/) came from a disposable MySQL 8.4 database and `olakego/source-mysql:v1.3.0` (image digest `sha256:d10112df17d6caaebee42513a7e5fdc2e7c61825f6bf3c4163f66d6f61dc3cf6`). Each table had 50,000 synthetic rows with an INT, BINARY(16), or VARBINARY(16) primary key. Discovery produced both split catalogs. The CDC sync to local Parquet yielded an in-progress checkpoint and a completed checkpoint. JSON was reformatted and the global binlog metadata removed. Only the captured files are needed for tests.
