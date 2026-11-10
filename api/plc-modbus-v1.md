# PLC Modbus v1

FMS is the TCP client; PLC is the server. Default port 502, unit 1.
Addresses below are zero-based. Bits are packed least significant bit first.
Station order: R1, R2, R3, B1, B2, B3 (i = 0..5).

## Discrete inputs (function 02)
Read address 0, count 19 every cycle.

| Address | Meaning |
| --- | --- |
| 0 | Field E-stop pressed |
| 1 + 2*i | Station i E-stop pressed |
| 2 + 2*i | Station i A-stop pressed |
| 13 + i | Station i button box wiring healthy |

PLC interprets normally closed wiring and provides pressed states directly.
FMS does not derive press counters.

## Coils (function 0F)
Written from address 0 every cycle, including gaps as false.

| Address | Meaning |
| --- | --- |
| 0 | Heartbeat, toggles each cycle |
| 1 | Match reset, five successful writes per rising edge |
| 2 | Stack red |
| 3 | Stack blue |
| 4 | Stack orange |
| 5 | Stack green |
| 6 | Stack buzzer |
| 7 | Field reset light |
| Configured, >=8 | Named season outputs; 16+ recommended |

PLC must drop outputs when heartbeat stops. FMS attempts a zero write on exit.
A single write supports at most 1968 coils, so the highest usable address is 1967.

## Holding registers (function 03)

| Address | Meaning |
| --- | --- |
| Configured, 0..1999 | Named unsigned 16-bit season counters |

Registers are read as one block from minimum through maximum configured address.
The block may contain at most 125 registers. Names must be globally unique.
Default polling period is 100 ms; default request timeout is 300 ms.
Inputs are unhealthy after a failed cycle or three periods without success.

## Simulator

Run: go run ./tools/plc-sim -addr 127.0.0.1:5020
Use -registers red_hub_count=0,blue_hub_count=1 to define register names.
Commands: estop field on, estop R1 on, astop B2 off, box R3 off,
reg red_hub_count 12, hang on, hang off, coils, quit.
Boxes start healthy. Other inputs, registers and coils start zero.

## 2026 REBUILT

Counts are cumulative per match. The PLC resets them on the match reset pulse (coil 1). Addresses are zero based and configurable on the devices page.

| Kind | Name | Label | Default address |
|---|---|---|---|
| Holding register | red_hub_count | 紅方 Hub 計數 | 0 |
| Holding register | blue_hub_count | 藍方 Hub 計數 | 1 |
| Coil | red_hub_motor | 紅方 Hub 馬達 | 16 |
| Coil | blue_hub_motor | 藍方 Hub 馬達 | 17 |
| Coil | red_hub_light | 紅方 Hub 燈號 | 18 |
| Coil | blue_hub_light | 藍方 Hub 燈號 | 19 |
