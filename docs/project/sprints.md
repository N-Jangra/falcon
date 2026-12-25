# FTP Tunnel App - Sprint Planning

The work, split into sprints with deliverables and dependencies.

---

## **Progress** (26 December 2026)

| Sprints | State |
|---------|-------|
| 0-11 | Done |
| 12 | Partly done |

`[x]` is done; `[ ]` is not done, with a note where part of it exists.

---

## **Sprint 0: Planning & Setup** (2-3 days)
**Goal:** Project foundation and development environment

### Tasks:
- [x] Define detailed requirements document
- [x] Set up Git repository
- [x] Create project structure
- [x] Initialize Go module
- [x] Install core dependencies
- [x] Set up development environment
- [x] Create initial README

### Deliverables:
- Project skeleton with proper folder structure
- `go.mod` and `go.sum` files
- Development environment documentation

### Dependencies:
None

---

## **Sprint 1: Core Infrastructure** (3-5 days)
**Goal:** Configuration and logging foundation

**Status:** Done. Coverage: config 93%, logger 90%.

### Tasks:
- [x] Implement configuration management (`internal/config/`)
  - YAML parsing
  - Command-line flags
  - Config validation
- [x] Create logging module (`internal/logger/`)
  - Structured logging with logrus
  - Log levels configuration
  - File and console output
- [x] Write unit tests for config and logger
- [x] Create example configuration files

### Deliverables:
- Working configuration system
- Functional logging system
- `config.example.yaml`
- Unit tests (>80% coverage)

### Dependencies:
Sprint 0

---

## **Sprint 2: Protocol & Authentication** (4-5 days)
**Goal:** Define communication protocol and security

**Status:** Done. Coverage: auth 96%, protocol 93%. Session tokens can be generated but nothing uses them.

### Tasks:
- [x] Design and implement custom protocol (`pkg/protocol/`)
  - Message types definition
  - Serialization/deserialization
  - Message framing (length prefix)
- [x] Implement authentication module (`internal/auth/`)
  - Bcrypt password hashing
  - Authentication handshake
  - Session token generation (optional)
- [x] Write protocol encoder/decoder tests
- [x] Write authentication tests
- [x] Document protocol specification

### Deliverables:
- Protocol package with message handling
- Authentication system
- Protocol documentation (Markdown)
- Unit tests (>85% coverage)

### Dependencies:
Sprint 1

---

## **Sprint 3: Basic Tunnel Server** (5-7 days)
**Goal:** Minimal viable tunnel server

**Status:** Done. Shutdown lets running transfers finish (`shutdown_timeout`).

### Tasks:
- [x] Implement basic TCP server (`internal/tunnel/server.go`)
  - Accept connections
  - Authentication handshake
  - Connection registry
- [x] Implement FTP connection logic
  - Connect to local FTP server
  - Basic error handling
- [x] Create simple data proxying
  - Bidirectional copy
  - Connection cleanup
- [x] Build server executable (`cmd/server/main.go`)
- [x] Write integration tests
- [x] Add graceful shutdown

### Deliverables:
- Working tunnel server (no TLS yet)
- Server binary
- Basic integration tests
- Server usage documentation

### Dependencies:
Sprint 2

---

## **Sprint 4: Basic Tunnel Client** (5-7 days)
**Goal:** Minimal viable tunnel client

**Status:** Done. Transfers also finish when the client is stopped.

### Tasks:
- [x] Implement TCP client (`internal/tunnel/client.go`)
  - Connect to tunnel server
  - Perform authentication
  - Handle authentication failures
- [x] Implement local FTP listener
  - Accept local connections
  - Forward to tunnel
- [x] Create bidirectional proxy
  - Data forwarding
  - Connection management
- [x] Build client executable (`cmd/client/main.go`)
- [x] Write integration tests
- [x] Test end-to-end flow

### Deliverables:
- Working tunnel client (no TLS yet)
- Client binary
- End-to-end working FTP tunnel (unencrypted)
- Client usage documentation

### Dependencies:
Sprint 3

---

## **Sprint 5: TLS Encryption** (3-4 days)
**Goal:** Secure the tunnel with encryption

**Status:** Done. The server warns when its certificate is close to expiry.

### Tasks:
- [x] Implement TLS configuration (`internal/config/tls.go`)
  - Certificate loading
  - Self-signed cert generation
  - TLS config builder
- [x] Add TLS to server
  - TLS listener
  - Certificate management
- [x] Add TLS to client
  - TLS dialer
  - Certificate verification
  - Optional cert pinning
- [x] Update tests for TLS
- [x] Create certificate generation tool

### Deliverables:
- TLS-encrypted tunnel
- Certificate generation utility
- Updated binaries with TLS support
- TLS configuration documentation

### Dependencies:
Sprint 4

---

## **Sprint 6: Connection Management** (4-5 days)
**Goal:** Robust connection handling

**Status:** Done. Pooling keeps spare connections ready; used ones are never reused, as they are logged in. Heartbeat runs on command connections.

### Tasks:
- [x] Implement connection pooling
  - Pool management
  - Connection reuse
  - Resource limits
- [x] Add connection timeout handling
  - Read/write timeouts
  - Idle connection detection
- [x] Implement auto-reconnection logic (client)
  - Exponential backoff
  - Max retry configuration
  - Connection state management
- [x] Add keep-alive/heartbeat mechanism
- [x] Implement max connections limit
- [x] Write reliability tests

### Deliverables:
- Stable connection management
- Auto-reconnection feature
- Connection pooling
- Reliability test suite

### Dependencies:
Sprint 5

---

## **Sprint 7: Concurrent Connections** (4-5 days)
**Goal:** Handle multiple simultaneous FTP sessions

**Status:** Done. 60 transferring sessions in tests, 130 between two machines; no leak found.

### Tasks:
- [x] Refactor for goroutine-per-connection model
- [x] Implement connection tracking
  - Active connection map
  - Connection ID assignment
  - Thread-safe operations
- [x] Add connection lifecycle management
  - Proper cleanup
  - Resource deallocation
- [x] Implement concurrent session tests
- [x] Load testing (50+ concurrent connections)
- [x] Memory leak detection and fixes

### Deliverables:
- Multi-session support
- Connection tracking system
- Load test results
- Performance benchmarks

### Dependencies:
Sprint 6

---

## **Sprint 8: Monitoring & Statistics** (3-4 days)
**Goal:** Add observability features

**Status:** Done. `/healthz`, `/readyz` and `/stats`; see [the dashboard guide](../guides/dashboard.md).

### Tasks:
- [x] Implement bandwidth monitoring
  - Transfer rate tracking
  - Per-connection statistics
  - Aggregate metrics
- [x] Add connection metrics
  - Active connections counter
  - Connection duration
  - Success/failure rates
- [x] Create statistics collector
  - In-memory stats storage
  - Periodic aggregation
- [x] Enhance logging with metrics
- [x] Add health check endpoints

### Deliverables:
- Bandwidth monitoring system
- Connection statistics
- Health check functionality
- Metrics documentation

### Dependencies:
Sprint 7

---

## **Sprint 9: Web Dashboard** (5-6 days)
**Goal:** Visual monitoring interface

**Status:** Done. Password-protected page at `/`, off by default, loopback only; updates by polling (no WebSocket). Screenshot in [images/dashboard.png](../images/dashboard.png).

### Tasks:
- [x] Design dashboard UI (HTML/CSS/JS)
  - Connection list view
  - Real-time statistics
  - System status
- [x] Implement HTTP server for dashboard
  - REST API for metrics
  - WebSocket for real-time updates (optional)
  - Static file serving
- [x] Create dashboard endpoints
  - `/status` - System health
  - `/connections` - Active connections
  - `/stats` - Statistics
- [x] Add dashboard authentication
- [x] Make dashboard optional (config flag)

### Deliverables:
- Web-based monitoring dashboard
- REST API for metrics
- Dashboard documentation
- Screenshots/demo

### Dependencies:
Sprint 8

---

## **Sprint 10: Advanced Features** (5-7 days)
**Goal:** Polish and advanced functionality

**Status:** Done. See the [guides](../guides/).

### Tasks:
- [x] Implement IP whitelist/blacklist
  - IP filtering logic
  - Dynamic rule updates
- [x] Add compression support (optional)
  - Gzip compression
  - Configurable compression levels
- [x] Implement rate limiting
  - Connection rate limits
  - Bandwidth throttling
- [x] Add access logging
  - Connection audit logs
  - Transfer logs
- [x] Create admin CLI commands
  - List connections
  - Kill connection
  - Reload config

### Deliverables:
- IP filtering system
- Rate limiting
- Admin CLI tools
- Advanced features documentation

### Dependencies:
Sprint 9

---

## **Sprint 11: Testing & Hardening** (5-6 days)
**Goal:** Comprehensive testing and bug fixes

**Status:** Done. Coverage 90-100% by package (94% overall). Reports: [security](../reports/security.md), [performance](../reports/performance.md). The security review was not done by an outside party.

### Tasks:
- [x] Write comprehensive unit tests
  - Target >90% code coverage
  - Edge case testing
- [x] Integration testing
  - Full end-to-end scenarios
  - Failure scenario testing
- [x] Security testing
  - Penetration testing basics
  - Authentication bypass attempts
  - TLS configuration validation
- [x] Performance testing
  - Stress testing
  - Memory profiling
  - CPU profiling
- [x] Fix identified bugs
- [x] Code review and refactoring

### Deliverables:
- Test coverage report (>90%)
- Security audit report
- Performance benchmark results
- Bug fix documentation

### Dependencies:
Sprint 10

---

## **Sprint 12: Documentation & Deployment** (3-4 days)
**Goal:** Production-ready release

### Tasks:
- [x] Write comprehensive README
  - Installation guide
  - Configuration guide
  - Troubleshooting section
- [x] Create user documentation — see [the index](../README.md)
  - Quick start guide
  - Architecture overview
  - API documentation
- [ ] Write deployment guides — partial: Linux service example (untried); no Docker or Windows
  - Linux service setup
  - Docker deployment
  - Windows service setup
- [ ] Create release builds
  - Multi-platform binaries
  - Checksums and signatures
- [ ] Set up CI/CD pipeline (optional)
- [ ] Create Docker images
- [ ] Write CHANGELOG

### Deliverables:
- Complete documentation
- Release binaries (Linux, Windows, macOS)
- Docker images
- Deployment guides
- Version 1.0.0 release

### Dependencies:
Sprint 11

---

## **Sprint Timeline Summary**

| Sprint | Duration | Focus Area | Team Size |
|--------|----------|------------|-----------|
| 0 | 2-3 days | Setup | 1 dev |
| 1 | 3-5 days | Infrastructure | 1 dev |
| 2 | 4-5 days | Protocol & Auth | 1-2 devs |
| 3 | 5-7 days | Server | 1-2 devs |
| 4 | 5-7 days | Client | 1-2 devs |
| 5 | 3-4 days | Encryption | 1 dev |
| 6 | 4-5 days | Connection Mgmt | 1-2 devs |
| 7 | 4-5 days | Concurrency | 1-2 devs |
| 8 | 3-4 days | Monitoring | 1 dev |
| 9 | 5-6 days | Dashboard | 1-2 devs |
| 10 | 5-7 days | Advanced Features | 1-2 devs |
| 11 | 5-6 days | Testing | 2 devs |
| 12 | 3-4 days | Documentation | 1 dev |

**Total Duration:** ~50-70 days (10-14 weeks)
**Minimum Viable Product (MVP):** After Sprint 4 (basic working tunnel)
**Production Ready:** After Sprint 12

---

## **Sprint Priorities**

### Critical Path (Must Complete):
- Sprints 0-6: Foundation and basic functionality
- Sprint 11: Testing and hardening
- Sprint 12: Documentation

### High Priority (Should Complete):
- Sprint 7: Concurrent connections
- Sprint 8: Monitoring

### Medium Priority (Nice to Have):
- Sprint 9: Web dashboard
- Sprint 10: Advanced features

---

## **Risk Management**

| Sprint | Risk | Mitigation |
|--------|------|------------|
| 3-4 | FTP protocol complexity | Research FTP active/passive modes early |
| 5 | TLS certificate issues | Test with self-signed certs first |
| 7 | Concurrency bugs | Extensive race condition testing |
| 11 | Performance bottlenecks | Profile early and often |
