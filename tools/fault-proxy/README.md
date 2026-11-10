# Fault proxy

Run `go run ./tools/fault-proxy -listen 127.0.0.1:15020 -target 127.0.0.1:5020 -control 127.0.0.1:9150`.
Add `-udp` for datagrams. Each UDP client gets its own upstream socket so replies return to that client.

The optional control API has `GET /health`, `GET /state`, `POST /fault`, and `POST /reset`.
For example, post `{"mode":"blackhole","latencyMs":200,"lossPercent":10}` to `/fault`.
Omitted fields preserve their values. Reset restores pass mode, zero latency, and zero loss.

Modes are `pass`, `refuse` (close new TCP connections), `blackhole` (discard traffic), and
`reset` (close existing sockets once, then return to pass). UDP refuse discards datagrams.
Latency applies in each direction. Loss applies only to UDP datagrams; TCP loss is modeled
with latency instead. Byte counters count successfully forwarded bytes and survive fault reset.

Controls have no authentication. They bind only to loopback unless `-control-any` explicitly allows otherwise.
