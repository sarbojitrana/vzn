# json-parser

Type:  service
Stack: GO, POSTGRES JSONB, TERN, DOCKER, REACT UI

A configurable parser that turns workflow event payloads into normalised
Postgres rows from a spreadsheet-defined mapping — adding a service is a row
in a sheet, not a code change. Repository abstractions over pgx, JSONB for the
parts that stay unstructured, Tern migrations, Docker Compose for the whole
thing. The pattern behind my work at NIC.

## Links

Source: https://github.com/sarbojitrana/json-parser

## Example

$ head -3 mappings.csv
service,json_path,column,type
workflow,$.event.id,event_id,uuid
workflow,$.payload,raw,jsonb

$ ./parser --service workflow event.json
10 fields → workflow_events  1 row · jsonb 2.1 kB
