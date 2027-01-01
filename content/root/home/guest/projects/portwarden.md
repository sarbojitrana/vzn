# portwarden

Type:  cli
Stack: GO, ZERO DEPS, PROCFS, BASELINE + WATCH

Watches this machine's listening TCP/UDP sockets and flags anything that
drifts from an approved baseline — a new port, a baselined port whose owning
process or user changed, or a service that quietly stopped listening. Reads
/proc/net/{tcp,udp} directly and resolves socket inodes to PIDs through
/proc/[pid]/fd, so it has no runtime dependencies at all.

## Links

Source: https://github.com/sarbojitrana/portwarden

## Example

$ portwarden diff --scope world

NEW       tcp/8080    node        uid 1000
SQUATTED  tcp/5432    postgres → pgbouncer
MISSING   tcp/9100    node_exporter

3 findings · 11 listeners · baseline 08-18
