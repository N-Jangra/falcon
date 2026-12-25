# Performance

Measured on 26 December 2026. Server machine and test figures vary; rerun with
`make load`, `make bench` and `make profile`.

## Two machines

Client on an i5-12450HX laptop, Falcon and pyftpdlib on a 4-core virtual machine
on the same local network, TLS on.

| Test | Result |
|---|---|
| One 100-200 MB download | 550-700 MB/s |
| 60 downloads of 100 MB at once | all correct |
| 130 downloads of 1 MB at once | all correct |
| 10 MB/s bandwidth limit | 9.9 MB/s |
| Server memory afterwards | under 30 MB |

This says nothing about slow or lossy links.

## One machine

| Test | Result |
|---|---|
| Benchmark: log in and fetch 1 MiB | 415 MB/s, 2.5 ms each |
| 240 transfers, 60 at a time | goroutines and open files unchanged |

## Profile

CPU time is mostly network system calls (over half) and copying. TLS and bcrypt
are no longer significant.

Every transfer logs in. Checking the password with bcrypt each time limited the
benchmark to 9 MB/s; remembering the last password that passed raised it about
45 times. Wrong passwords still cost a full bcrypt check.

## Compression

`client.compression` helps text on a slow link. On a fast network it usually
costs more time than it saves, and it does not shrink files that are already
compressed. Leave it off unless the link is the bottleneck.
