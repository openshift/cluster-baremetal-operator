# Test Plan: [TP] Enable IPE (Ironic Prometheus Exporter) on OCP — Asynchronous Metric Collection and Performance

*Structured per IEEE 829 (Standard for Software and System Test Documentation), Test Plan outline.*

---

## 1. Test Plan Identifier

| Field | Value |
|---|---|
| Identifier | `TP-OCPSTRAT-2645-v1.15` |
| Feature | [OCPSTRAT-2645](https://redhat.atlassian.net/browse/OCPSTRAT-2645) — [TP] Enable IPE on OCP: asynchronous metric collection and performance |
| Engineering epic | [METAL-1669](https://redhat.atlassian.net/browse/METAL-1669) |
| Test plan task | [METAL-2013](https://redhat.atlassian.net/browse/METAL-2013) |
| Target release | OpenShift 5.1 |
| Component under test | `ironic-image` (Ironic conductor plus `ironic-prometheus-exporter` container), with integration through `cluster-baremetal-operator` (CBO) and Cluster Monitoring Operator (CMO) |
| QA contact | Jad Haj Yahya |
| Status | Draft |
| Date | 2026-12-17 |

**Revision history**

| Version | Date | Change |
|---|---|---|
| v1.0 | 2026-11-08 | Initial draft |
| v1.1 | 2026-11-09 | Aligned with CBO behavior (effective interval default 60 s, `sensorCollectionInterval` and `disableDefaultPrometheusRules` CR fields, ServiceMonitor without TLS/auth). Added TC-IPE-052/053, e2e automation status (§6.4.1), RK-10/RK-11, and resolved Open Question 3. |
| v1.2 | 2026-11-09 | Review fixes: full label-set comparison for stable labels (§6.2, TC-IPE-033); initial payload before blackholing and alert check moved to TC-IPE-044 (TC-IPE-012); fresh-payload requirement (TC-IPE-052); cycle completion defined independently of notifications (TC-IPE-060); P1 exit criterion split by environment; planned restarts excluded from the failure criterion (§7). |
| v1.3 | 2026-11-10 | Review fixes: label-set comparison uses active series only (§6.2); TC-IPE-052 requires a fresh timestamp and a sensor metric from the same Redfish host; L2 latency profile split into delayed and timed-out nodes (§6.3.5, TC-IPE-060). |
| v1.4 | 2026-11-10 | Review fixes: label-set snapshots must contain sensor series (§6.2, TC-IPE-033); TC-IPE-052 requires a deployed Redfish host and async-path evidence; one fixed L2 delay for both images (§6.3.5). |
| v1.5 | 2026-11-10 | Review fixes: TC-IPE-052 checks a single fresh notification file and requires host-specific async evidence; same per-request timeout for both L2 runs (§6.3.5). |
| v1.6 | 2026-11-10 | Review fixes and self-review: rendered config path (TC-IPE-001/002); DEBUG is the default log level (F-16, TC-IPE-035); TC-IPE-011/012 distinguish async from sync; maintenance/state rules (TC-IPE-021, Q5); churn-based TC-IPE-034/036; upgrade expectations (TC-IPE-047); IPv6 exporter binding (TC-IPE-050, RK-13); host-specific async evidence and all Ironic error strings (TC-IPE-052, Q8); matched timeouts for L2 acceptance; Redfish scheme definition (§2.3.1); TC-IPE-051 deferral rule and 3+1 hardware for TC-IPE-044 (§7, §11.1); provisional thresholds (RK-2); stale files for deleted nodes (RK-12). |
| v1.7 | 2026-11-11 | Review fixes: TC-IPE-011 places the slow nodes at the front of the collector's queue and uses each slow node's actual completion time; TC-IPE-036 requires every replacement node to produce a notification before it is deleted. |
| v1.8 | 2026-11-26 | Architect review: OCPSTRAT-2645 is Tech Preview, not GA; baseline moved to ironic-image `5fdaa23` (#973, async collection on by default, `enable_async_collection`); sync performance baseline is a pre-#973 5.1 nightly; deprecated `Power`/`Thermal` handling removed from scope (handled as a bug); scale target and installation method clarified; in-cluster IPMI regression case added (TC-IPE-054). |
| v1.9 | 2026-12-07 | Architect answers to the open questions: async options from upstream change 1007649 (R15); host-specific async log message; 60 s interval kept (telco requirement); same-build sync baseline via `OS_SENSOR_DATA__ENABLE_ASYNC_COLLECTION=false`; IPI-only scope with telco scenarios tested by Telco; new RK-14 (`wait_timeout` longer than the interval). |
| v1.10 | 2026-12-14 | Q7 confirmed by the architect: the unauthenticated endpoint is acceptable for TP; the GA epic will fix it (RK-11). |
| v1.11 | 2026-12-15 | Aligned with the CBO PR #683 review: TC-IPE-041 folded into OCP-88191; TC-IPE-044 picks hosts by Machine role; TC-IPE-046 adds a hold window; TC-IPE-049 checks the collection cadence instead of a pod restart; TC-IPE-052 automated; §6.4.1 updated. |
| v1.12 | 2026-12-15 | TC-IPE-042 counts only payloads newer than the metal3 pod's start; first full e2e run (all specs pass on a 5.1 cluster, §6.4.1). |
| v1.13 | 2026-12-15 | Per the CBO PR #683 review by Ironic maintainers, e2e checks use public interfaces only: TC-IPE-052 and TC-IPE-049 read the IPE metrics endpoint instead of conductor logs and notification files. TC-IPE-044 requires a fresh payload after re-attach; TC-IPE-046 requires every recorded BMH to be present. |
| v1.14 | 2026-12-16 | TC-IPE-046 tracks only BMHs in steady states (`provisioned`, `externally provisioned`, `available`), fails if there are none, and accepts `OK` as a settled operationalStatus. |
| v1.15 | 2026-12-17 | TC-IPE-046 tracks only steady BMHs at operationalStatus `OK` (after waiting up to 5 min for hosts in `error` to recover) and requires `OK` afterwards; `ready` and `unmanaged` count as steady; with no host to track the check is skipped, not failed. |

---

## 2. Introduction

### 2.1 Purpose

This plan describes the scope, approach, resources, and schedule for verifying the OCP 5.1 increment of the Ironic Prometheus Exporter (IPE) feature. This increment ships as **Technology Preview (TP)**; the base exporter enablement is already GA (OCPSTRAT-3074). **In OCP 5.1 the scope is limited to performance and asynchronous metric collection.** New metrics (chassis sensors, NIC port metrics, PCI devices, threshold-based alert rules) belong to OCP 5.2 and are tracked in [OCPSTRAT-3992](https://redhat.atlassian.net/browse/OCPSTRAT-3992).

The goal: confirm that Ironic's sensor-data collection from Redfish BMCs, now running asynchronously, stays correct, scales to the per-conductor node counts in §6.1 (up to 500 nodes per conductor with virtual BMCs; the 3500-SNO hub scale is out of scope, see §5), puts no unacceptable load on the BMCs or the Ironic conductor, and still delivers metrics through IPE into OpenShift Monitoring and on to RHACM Observability.

### 2.2 Background

- **TP (4.21):** [OCPSTRAT-2378](https://redhat.atlassian.net/browse/OCPSTRAT-2378) shipped IPE as Tech Preview.
- **Initial GA:** [OCPSTRAT-3074](https://redhat.atlassian.net/browse/OCPSTRAT-3074) (Closed) delivered the base GA enablement.
- **This increment (5.1):** replaces the synchronous, conductor-thread-bound Redfish sensor polling with an asynchronous Redfish client and asynchronous sensor collection. It also includes these hardening items:
  - Use `$expand` from sushy (fewer Redfish round-trips).
  - Use only stable identifiers as metric labels.
  - Reduce log noise during collection.

  Handling of the deprecated Redfish `Power`/`Thermal` resources is not part of this increment; it is handled as a bug (METAL-1448, see §5).

### 2.3 Current implementation in `ironic-image` (baseline for testing, at [`5fdaa23`](https://github.com/openshift/ironic-image/tree/5fdaa2337c0d365688fbc1fc516ccf65288589e0))

[openshift/ironic-image#973](https://github.com/openshift/ironic-image/pull/973) (METAL-2035, merged 2026-11-25) pinned the Ironic fork with the async code and enabled async sensor collection by default. From that commit on, enabling IPE also enables async collection.

| Item | Location | Behavior |
|---|---|---|
| Exporter entrypoint | [scripts/runironic-exporter](https://github.com/openshift/ironic-image/blob/5fdaa2337c0d365688fbc1fc516ccf65288589e0/scripts/runironic-exporter) | Forces `SEND_SENSOR_DATA=true` and `PROVISIONING_IP=127.0.0.1`, then runs `gunicorn` with 4 workers serving `ironic_prometheus_exporter.app.wsgi` on `${FLASK_RUN_HOST:-0.0.0.0}:${FLASK_RUN_PORT:-9608}`. Serves HTTPS when `IRONIC_PROMETHEUS_EXPORTER_TLS_SETUP=true` (certificate and key from `IRONIC_PROMETHEUS_EXPORTER_CERT_FILE`/`_KEY_FILE`), plain HTTP otherwise |
| Feature toggle | [scripts/configure-ironic.sh:46](https://github.com/openshift/ironic-image/blob/5fdaa2337c0d365688fbc1fc516ccf65288589e0/scripts/configure-ironic.sh#L46) | `SEND_SENSOR_DATA` defaults to `false` |
| Shared notification directory | [scripts/configure-ironic.sh:93](https://github.com/openshift/ironic-image/blob/5fdaa2337c0d365688fbc1fc516ccf65288589e0/scripts/configure-ironic.sh#L93) | Creates `/shared/ironic_prometheus_exporter` |
| Ironic config | [ironic-config/ironic.conf.j2:244-262](https://github.com/openshift/ironic-image/blob/5fdaa2337c0d365688fbc1fc516ccf65288589e0/ironic-config/ironic.conf.j2#L244-L262) | When `SEND_SENSOR_DATA=true`: `[oslo_messaging_notifications] driver=prometheus_exporter`, `location=/shared/ironic_prometheus_exporter`, `transport_url=fake://`; `[sensor_data] interval=160` (must not go below 120 s) and **`enable_async_collection = true`** (async collection is the default); `[metrics] backend=collector`. `debug = true` is set globally (line 13) |
| Config override | [README.md:79-83](https://github.com/openshift/ironic-image/blob/5fdaa2337c0d365688fbc1fc516ccf65288589e0/README.md#L79-L83) | `OS_<SECTION>__<OPTION>` environment variables override rendered config (for example `OS_SENSOR_DATA__INTERVAL`) |
| Pinned sources | [requirements.cachito](https://github.com/openshift/ironic-image/blob/5fdaa2337c0d365688fbc1fc516ccf65288589e0/requirements.cachito) | `openshift/openstack-ironic@0c02313`, `openshift/openstack-ironic-prometheus-exporter@b13452c`, `openshift/openstack-sushy@44bc68f`; `prometheus_client==0.22.1` |

### 2.3.1 Current implementation in `cluster-baremetal-operator` (OCP integration baseline)

On OCP, CBO sets the Ironic environment, so the effective defaults differ from the standalone `ironic-image` defaults above.

| Item | Location | Behavior |
|---|---|---|
| CR API | `api/v1alpha1/provisioning_types.go` (`PrometheusExporter`) | `enabled` (bool); `sensorCollectionInterval` (int, CRD `default: 60`, `minimum: 60`); `disableDefaultPrometheusRules` (bool, default `false`) |
| Ironic env | `provisioning/baremetal_pod.go` (`metal3-ironic` container) | When enabled: `SEND_SENSOR_DATA=true` and `OS_SENSOR_DATA__INTERVAL=<sensorCollectionInterval>`. **The effective default interval on OCP is 60 s, not the 160 s set in `ironic.conf.j2`.** |
| Exporter container | `provisioning/baremetal_pod.go` | `metal3-ironic-prometheus-exporter` container (`/bin/runironic-exporter`), port `metrics`/9608. The metal3 pod uses `hostNetwork: true`, so 9608 listens on the control-plane node IP. |
| ServiceMonitor | `provisioning/state_service.go` | `metal3-ironic-prometheus-exporter`, a single endpoint `port: metrics` with **no scheme, TLS, or bearer-token settings** (plain HTTP scrape). Deleted when disabled. |
| PrometheusRule | `provisioning/state_service.go` | `metal3-defaults` (`baremetal.health`, `baremetal.monitoring`). `BaremetalStaleMetrics`: `(time() - baremetal_last_payload_timestamp_seconds) > 300`, `for: 5m`. Deleted when disabled or when `disableDefaultPrometheusRules=true`. |
| Redfish/iDRAC host (definition used in this plan) | BMO `pkg/hardwareutils/bmc` | A BMH whose BMC address scheme BMO maps to an Ironic driver that IPE parses as Redfish. `redfish` driver: `redfish`, `redfish-virtualmedia`, `redfish-uefihttp`, `ilo5-redfish`, `ilo5-virtualmedia`. `idrac` driver (IPE parses `hardware.idrac.metrics` as Redfish): `idrac-redfish`, `idrac-virtualmedia`. |
| Stale-series behavior | IPE `messaging.py` / `app/exporter.py` (upstream) | IPE writes one file per node (`<node_name>-<event_type>`) and never deletes it; `/metrics` concatenates every file. A node that stops reporting keeps its last `baremetal_last_payload_timestamp_seconds`, so `BaremetalStaleMetrics` fires for it. BMO names Ironic nodes `<namespace>~<bmh name>` (`node_name` label). |

### 2.4 References

| ID | Document |
|---|---|
| R1 | [OCPSTRAT-2645](https://redhat.atlassian.net/browse/OCPSTRAT-2645) — Feature definition (functional and non-functional requirements, hardware BoM) |
| R2 | [RFE-8439](https://redhat.atlassian.net/browse/RFE-8439) — Extend Metal3 server metrics collection |
| R3 | Ironic spec: async metrics collection — https://review.opendev.org/c/openstack/ironic-specs/+/972754 ([METAL-1710](https://redhat.atlassian.net/browse/METAL-1710)) |
| R4 | Async Redfish client — https://review.opendev.org/c/openstack/ironic/+/970450 ([METAL-1965](https://redhat.atlassian.net/browse/METAL-1965)) |
| R5 | Async sensor data collection — [METAL-1966](https://redhat.atlassian.net/browse/METAL-1966) |
| R6 | Log-noise reduction — https://review.opendev.org/c/openstack/ironic/+/976767 ([METAL-1753](https://redhat.atlassian.net/browse/METAL-1753)) |
| R7 | Deprecated Redfish sensor endpoints — https://review.opendev.org/c/openstack/sushy/+/989988 ([METAL-1448](https://redhat.atlassian.net/browse/METAL-1448)). Out of scope for this plan; handled as a bug |
| R8 | Stable metric labels — https://bugs.launchpad.net/ironic-prometheus-exporter/+bug/2129602 ([METAL-1657](https://redhat.atlassian.net/browse/METAL-1657)) |
| R9 | `$expand` usage — [METAL-1646](https://redhat.atlassian.net/browse/METAL-1646) |
| R10 | CBO e2e gap — [OCPBUGS-130526](https://redhat.atlassian.net/browse/OCPBUGS-130526), https://github.com/openshift/cluster-baremetal-operator/pull/683 |
| R11 | Polarion cases: OCP-88191, OCP-90681, OCP-90682, OCP-90683, OCP-90726, OCP-91036 (TC-IPE-049), OCP-91037 (TC-IPE-053), OCP-91038 (TC-IPE-044) |
| R12 | Docs epic — [OSDOCS-17339](https://redhat.atlassian.net/browse/OSDOCS-17339) |
| R13 | Scale design doc (linked from R1) |
| R14 | IEEE 829-2008, Standard for Software and System Test Documentation |
| R15 | Upstream Ironic "Async Sensor Data Collection" (merged) — https://review.opendev.org/c/openstack/ironic/+/1007649 (options in `ironic/conf/sensor_data.py`, collection in `ironic/conductor/manager.py`) |

---

## 3. Test Items

| # | Item | Version / Source |
|---|---|---|
| TI-1 | `ironic-image` container (OCP build, `Dockerfile.ocp`) | OCP 5.1 payload |
| TI-2 | Ironic conductor with the async Redfish client and async sensor collection | `openshift/openstack-ironic` at the commit pinned in `requirements.cachito` |
| TI-3 | `ironic-prometheus-exporter` (IPE) | `openshift/openstack-ironic-prometheus-exporter` at the pinned commit |
| TI-4 | `sushy` Redfish library (`$expand`) | `openshift/openstack-sushy` at the pinned commit |
| TI-5 | `cluster-baremetal-operator`: `Provisioning.spec.prometheusExporter` (`enabled`, `sensorCollectionInterval`, `disableDefaultPrometheusRules`), ServiceMonitor `metal3-ironic-prometheus-exporter`, PrometheusRule `metal3-defaults` | OCP 5.1 payload |
| TI-6 | Integration with CMO (platform Prometheus) and RHACM Observability | OCP 5.1 / supported RHACM release |

---

## 4. Features to Be Tested

### 4.1 Asynchronous sensor collection (primary focus)

| ID | Feature | Trace |
|---|---|---|
| F-1 | Sensor data is collected through the async Redfish client and published as notifications that IPE consumes | METAL-1965, METAL-1966 |
| F-2 | A slow, unresponsive, or erroring BMC does not block or delay collection for other nodes | METAL-1966, R3 |
| F-3 | Async collection does not delay other periodic conductor tasks (power-state sync, provisioning, inspection, cleaning) | R1 NFR Performance |
| F-4 | The collection interval holds and the minimum-interval rule is respected. Effective default: **60 s on OCP** (CBO `sensorCollectionInterval`, API minimum 60 s); 160 s only for standalone `ironic-image`. No BMC is polled more often than every 60 s. The conflict with the upstream ≥120 s guidance is tracked as RK-10. | ironic.conf.j2, CBO §2.3.1 |
| F-5 | Concurrency limits and timeouts for async collection work as configured: `[sensor_data]async_workers` (default 200) caps how many nodes are collected at once, and `[sensor_data]wait_timeout` (default 300 s) bounds the async batch. `enable_async_collection` defaults to `false` upstream; ironic-image sets it to `true` whenever sensor data is enabled. | R15 |
| F-6 | `$expand` reduces the Redfish request count per node per cycle | METAL-1646 |

### 4.2 Performance and scalability

| ID | Feature | Trace |
|---|---|---|
| F-7 | Conductor CPU, memory, thread/greenthread, and file-descriptor use while collecting from N nodes | R1 NFR Performance |
| F-8 | Collection-cycle duration as N grows (baseline sync vs async) | R1 NFR Performance |
| F-9 | Ironic API latency during collection | R1 NFR Performance |
| F-10 | IPE `/metrics` response time and payload size as N grows; gunicorn 4-worker behavior | runironic-exporter |
| F-11 | Disk growth of the shared notification directory (`/shared/ironic_prometheus_exporter`) | configure-ironic.sh |
| F-12 | Load on the BMC per node (requests per cycle, concurrent sessions) | R1 NFR Performance |
| F-13 | Federation of hardware metrics from many managed clusters to the RHACM hub. Volume and cardinality are measured, not full 3500-SNO scale. | R1 NFR Scalability |

### 4.3 Correctness and hardening

| ID | Feature | Trace |
|---|---|---|
| F-14 | Metric labels use only stable identifiers (no per-cycle churn, no new series after a conductor restart) | METAL-1657 |
| F-16 | Logs carry no excessive per-sensor or per-cycle messages at the default log level. The effective default is DEBUG: `ironic.conf.j2` sets `debug = true` and CBO does not override it. | METAL-1753 |
| F-17 | Metric values match the BMC's Redfish data (temperature, fan, power supply, drive, and other existing metrics) | R1 FR |

### 4.4 Integration and regression of the GA base

| ID | Feature | Trace |
|---|---|---|
| F-18 | Enable and disable through `Provisioning.spec.prometheusExporter.enabled` (Day-1 and Day-2) | OCP-88191 |
| F-19 | ServiceMonitor, PrometheusRule, and metrics port 9608 are created and removed | OCP-90681 (in OCP-88191) |
| F-20 | CMO scrapes `job=metal3-state` | OCP-90682 |
| F-21 | Default `baremetal.health` / `baremetal.monitoring` rule groups load, including `BaremetalStaleMetrics` | OCP-90683 |
| F-22 | Out-of-the-box default configuration, and user customization through the CBO CR field `spec.prometheusExporter.sensorCollectionInterval` (validated, minimum 60 s) and `OS_<SECTION>__<OPTION>` overrides (standalone) | R1 FR |
| F-23 | Metrics can be queried on the RHACM hub Observability service (Grafana/Thanos) | R1 FR |
| F-24 | Behavior with TLS, FIPS, IPv4/IPv6/dual-stack, and upgrade from 5.0 | Regression |
| F-25 | `spec.prometheusExporter.disableDefaultPrometheusRules` removes only the default PrometheusRule; the ServiceMonitor, metrics port, and scraping are unaffected | CBO §2.3.1 |

---

## 5. Features Not to Be Tested

| Item | Reason |
|---|---|
| New chassis sensor metrics (`/redfish/v1/Chassis/*/Sensors`) | OCP 5.2 scope — OCPSTRAT-3992 |
| Network port / transceiver metrics, PCI device metrics | OCP 5.2 scope — OCPSTRAT-3992 |
| Threshold-derived PrometheusRules generated from sensor thresholds | OCP 5.2 scope — OCPSTRAT-3992 |
| Full metric inventory analysis for Dell/HPE | OCP 5.2 scope |
| Smartctl metrics (RFE-5596) | Separate RFE, not committed |
| Reading sensors from `PowerSubsystem`/`ThermalSubsystem` and falling back to the deprecated `Power`/`Thermal` resources (METAL-1448) | Not implemented in Ironic yet and handled as a bug, outside this increment. The behavior will depend on hardware and firmware versions. Former F-15 and TC-IPE-031/032 were removed in v1.8. |
| Non-Redfish drivers (IPMI, iDRAC-WSMAN, iLO legacy) | Async client targets Redfish only. Regression checks only: TC-IPE-024 (component) and TC-IPE-054 (in-cluster IPMI BMH) verify these do not regress when sensor data is enabled. |
| ACM/ZTP-installed clusters and telco deployment scenarios | This plan covers IPI only. Telco tests with the hardware they want in the scenario they will use (architect, 2026-12-07; PM and the Ironic lead to confirm). |
| Full 3500-SNO hub federation scale | Owned by RHACM/Observability scale teams. This plan measures per-cluster contribution (series count, sample rate) for extrapolation. |
| OKD/SCOS image variants | Not a product deliverable for this feature |

---

## 6. Approach

### 6.1 Test levels

| Level | Owner | Description |
|---|---|---|
| Unit | Dev (upstream) | Ironic/sushy/IPE unit tests for the async client, timeouts, error paths, and label generation. QE reviews coverage. |
| Component | QE | Standalone `ironic-image` (podman) with sushy-tools / fake Redfish BMCs. Verifies config rendering, the exporter entrypoint, collection timing, and failure isolation. |
| Pre-merge (METAL-1672) | QE | Run the component suite against PR builds of the openshift forks. |
| Integration / e2e (METAL-1671) | QE | OCP 5.1 cluster with CBO; Ginkgo e2e for CBO/CMO integration (OCP-88191, 90681-90683) plus new async cases. |
| System (hardware) | QE | Real Dell (Prio 1) and HPE (Prio 2) servers from the BoM. |
| Performance / scale | QE + Perf | Virtual BMCs (sushy-tools emulator with delay injection) at 50/100/250/500 nodes per conductor. Real-hardware spot check. |
| CI (METAL-1670) | QE | Add the e2e cases to periodic Prow jobs for the bare-metal (virtual media / IPI) lanes. |

### 6.2 Techniques

- **Baseline comparison:** run the same performance scenarios against the **sync baseline** and the 5.1 async image. Because ironic-image sets `enable_async_collection = true` whenever sensor data is enabled (#973), the sync baseline is the same 5.1 image with `OS_SENSOR_DATA__ENABLE_ASYNC_COLLECTION=false`, which keeps all collection on the sync path (architect, Open Question 10). This isolates the async change within the same build. The performance runs use the standalone environment (§11.2), where the override is a container environment variable. The last 5.1 nightly before ironic-image `5fdaa23` is a fallback baseline. Record which baseline each run used. Async must not be worse on any measured axis and must improve cycle duration under BMC latency.
- **Fault injection:** a fake Redfish proxy (sushy-tools emulator or mitmproxy) adds delay, timeouts, HTTP 5xx/401/404, malformed JSON, and connection resets for a subset of nodes.
- **Equivalence partitioning** for the interval (`<60` rejected by the API, `=60` OCP default, `120`, `160` standalone default, large) and for concurrency/timeout settings.
- **Label-set comparison:** before and after restarts and BMC firmware resets, record the full label set of every active `{job="metal3-state"}` series and diff the two sets. Take each snapshot from an instant query of `{job="metal3-state"}` or from the raw IPE `/metrics` output. Do not use `/api/v1/series`: it also returns inactive series inside its time range, so old and new label sets can both appear and hide a change. Both snapshots must contain Redfish sensor series (`baremetal_*_status`, `baremetal_temp_*_celsius`) for every tested host; a snapshot with only `up` and scrape metrics is invalid. Any added, removed, or changed label value is churn. `count by (__name__)` is only a summary, because a label can change while the count stays the same.
- **Black-box** checks against Prometheus/Thanos APIs; **white-box** checks of rendered `ironic.conf` and conductor logs.

### 6.3 Test cases

Priority: **P1** = release-blocking, **P2** = high, **P3** = nice to have.

#### 6.3.1 Configuration and enablement (component)

| TC ID | Title | Steps (summary) | Expected result | Pri | Trace |
|---|---|---|---|---|---|
| TC-IPE-001 | Sensor collection is disabled by default | Start `ironic` container without `SEND_SENSOR_DATA`; inspect the rendered `/conf/ironic/ironic.conf` (`/etc/ironic/` holds only the template) | No `[oslo_messaging_notifications]`, `[sensor_data]`, or `[metrics]` sections; no notifications written to `/shared/ironic_prometheus_exporter` | P1 | F-22 |
| TC-IPE-002 | Enabling sensor data renders the correct config | `SEND_SENSOR_DATA=true`; inspect `/conf/ironic/ironic.conf` | `driver=prometheus_exporter`, `location=/shared/ironic_prometheus_exporter`, `transport_url=fake://`, `send_sensor_data=true`, `interval=160`, `backend=collector` | P1 | F-22 |
| TC-IPE-003 | Exporter entrypoint starts and serves `/metrics` | Run `runironic-exporter` sharing `/shared` with the conductor; `curl :9608/metrics` | HTTP 200, Prometheus text format, 4 gunicorn workers, no interface-detection failure (dummy `PROVISIONING_IP`) | P1 | F-10 |
| TC-IPE-004 | Custom host/port | Set `FLASK_RUN_HOST`/`FLASK_RUN_PORT` | Exporter binds to the given address | P3 | F-22 |
| TC-IPE-005 | `OS_` override takes precedence | `SEND_SENSOR_DATA=true` plus `OS_SENSOR_DATA__INTERVAL=300` | Effective interval is 300 s (confirmed in log timestamps) | P2 | F-22 |
| TC-IPE-006 | Async tuning options can be overridden | Set `OS_SENSOR_DATA__ASYNC_WORKERS`, `OS_SENSOR_DATA__WAIT_TIMEOUT`, and `OS_SENSOR_DATA__ENABLE_ASYNC_COLLECTION=false` (one at a time) | Concurrent BMC connections at the emulator ≤ `async_workers`; the async batch is cut off at `wait_timeout`; with `enable_async_collection=false` the conductor logs show only the sync path | P2 | F-5 |

#### 6.3.2 Asynchronous collection behavior (component, virtual BMCs)

| TC ID | Title | Steps (summary) | Expected result | Pri | Trace |
|---|---|---|---|---|---|
| TC-IPE-010 | Basic async collection | Enroll 10 Redfish nodes (sushy-tools); enable sensor data; wait 2 intervals | Metrics for all 10 nodes appear; one notification batch per interval; logs/stack show async client code path | P1 | F-1 |
| TC-IPE-011 | Slow BMCs do not delay the others | 20 nodes; 6 nodes (more than `[sensor_data]workers`, default 4) have a 60 s response delay, below the per-request timeout. Pick the 6 slow nodes from the front of the collector's processing order, as observed in a prior cycle (conductor DEBUG log or emulator request order), so fast nodes queue behind occupied workers in the sync path. Run on the 5.1 async image, and on the sync baseline (§6.2) as a negative control | Async: every fast node reports within the normal cycle time; slow nodes report late or time out; cycle time ≈ max(slow-node completion time, fast-node time), not the sum, where a slow node's completion time is its 60 s delay when it succeeds and the per-request timeout only when it times out; conductor logs show the async path. Sync baseline: fast nodes queued behind the occupied sync workers report late, which shows the case tells the two paths apart | P1 | F-2 |
| TC-IPE-012 | Unreachable BMC | Wait until IPE `/metrics` has a `baremetal_last_payload_timestamp_seconds` sample for node A; then blackhole node A's BMC IP and wait 3 intervals | Timeout after the configured value; error logged once per cycle (not per sensor); other nodes' timestamps keep advancing; node A's timestamp stops advancing while IPE keeps serving its last value; conductor logs show the async path (one blackholed node does not exhaust the sync workers, so the result alone does not prove async). The component environment has no Prometheus or CBO rule, so the `BaremetalStaleMetrics` alert is verified in-cluster by TC-IPE-044 | P1 | F-2, F-16 |
| TC-IPE-013 | BMC returns HTTP 5xx / 401 / malformed JSON | Inject errors for a subset of nodes | No conductor crash or traceback storm; failing nodes skipped; healthy nodes reported | P1 | F-2 |
| TC-IPE-014 | Connection reset mid-collection | Reset TCP during `$expand` response | Request fails cleanly; no leaked sessions or file descriptors (fd count stable across 20 cycles) | P2 | F-2, F-7 |
| TC-IPE-015 | Power-state sync is not delayed | 100 nodes, 30% with 30 s BMC latency | `[conductor]sync_power_state_interval` (60 s) keeps running on time; no "power state sync skipped/overrun" warnings | P1 | F-3 |
| TC-IPE-016 | Provisioning during collection | Deploy/clean 5 nodes while collection runs on 100 | Provisioning succeeds; deploy time within ±10% of baseline with collection off | P1 | F-3 |
| TC-IPE-017 | Interval holds | Default interval (60 s as set by CBO on OCP; 160 s standalone); measure 10 cycles | Cycle start drift ≤ 5 s; no overlapping cycles for a node | P1 | F-4 |
| TC-IPE-018 | Overlapping cycle protection | Interval 60 s (CBO minimum) and 120 s; BMC latency forces cycle > interval | A node is not polled again while its previous request is still in flight (no request pile-up) | P1 | F-4, F-12 |
| TC-IPE-019 | Concurrency limit respected | Set `[sensor_data]async_workers` to X (for example 50; default 200) with 200 nodes | Concurrent BMC connections ≤ X (measured at the emulator) | P2 | F-5 |
| TC-IPE-020 | `$expand` reduces Redfish calls | Count requests per node per cycle on an `$expand`-capable emulator vs. an emulator without `$expand` | Fewer requests with `$expand`; correct fallback when `$expand` is not advertised in `ProtocolFeaturesSupported` | P2 | F-6 |
| TC-IPE-021 | Node lifecycle states | Nodes in `enroll`, `manageable`, `available`, `active`, maintenance mode | Only nodes in the `active` provision state and not in maintenance are collected (`[sensor_data]enable_for_undeployed_nodes=False`; the baseline always skips maintenance nodes and has no option to include them) | P2 | F-1 |
| TC-IPE-022 | Node add/delete during collection | Enroll and delete nodes mid-cycle | No errors for deleted nodes beyond one cycle; new nodes appear within ≤ 2 intervals | P2 | F-1 |
| TC-IPE-023 | Conductor restart | Restart the `ironic` container during a cycle | Collection resumes; no duplicate series; IPE serves the last known values until refreshed | P2 | F-14 |
| TC-IPE-024 | Mixed drivers | Redfish + IPMI nodes with sensor data enabled | IPMI nodes keep their current behavior; no errors from the async path | P3 | F-1 |

#### 6.3.3 Metrics correctness and hardening

| TC ID | Title | Steps (summary) | Expected result | Pri | Trace |
|---|---|---|---|---|---|
| TC-IPE-030 | Values match the BMC | For each BoM server, compare IPE metric values with direct Redfish GETs (temperature, fan, PSU, drive health) | Values match within one collection interval; units correct | P1 | F-17 |
| TC-IPE-033 | Stable labels | Confirm sensor series exist for every tested host; record the full label set of every series (§6.2); restart conductor, restart IPE, reboot the BMC, wait 5 cycles; record again | Label sets identical: no series added, removed, or relabeled; no unique/per-cycle IDs in labels | P1 | F-14 |
| TC-IPE-034 | No alert flapping from label churn | Run 24 h on hardware with §6.2 label snapshots every hour. Where possible, keep one sensor in a Warning state (for example a drive or PSU fault) so a `Baremetal*Health` alert fires | No label change between any two snapshots; a firing alert stays firing without resolving and re-firing | P2 | F-14 |
| TC-IPE-035 | Log noise | Default log level (DEBUG, see F-16), 100 nodes, 1 h | No per-sensor lines at any level, including DEBUG; per-cycle summary only; failures logged once per node per cycle; log volume ≤ the agreed threshold (define with Dev; compared with the sync baseline) | P2 | F-16 |
| TC-IPE-036 | Notification directory growth | 100 nodes, 24 h; every hour delete 10 nodes and enroll 10 new ones; each replacement node must reach `active` and write a notification file before any later round deletes it (a node left in `enroll` writes nothing, see TC-IPE-021); record file count and directory size | Files for existing nodes are overwritten in place (one file per node and event type). Growth is at most one file per newly enrolled node, because IPE does not delete files for deleted nodes (§2.3.1, RK-12); the growth rate is recorded for the docs; no inode exhaustion | P2 | F-11 |

#### 6.3.4 OpenShift integration (e2e)

| TC ID | Title | Steps (summary) | Expected result | Pri | Trace |
|---|---|---|---|---|---|
| TC-IPE-040 (OCP-88191) | Enable/disable through Provisioning CR | Patch `spec.prometheusExporter.enabled=true`/`false` | `metal3` pod gains/loses the `metal3-ironic-prometheus-exporter` container; `metal3-state:9608/metrics` serves data when enabled and is unreachable when disabled | P1 | F-18 |
| TC-IPE-041 (OCP-90681, in OCP-88191) | ServiceMonitor, PrometheusRule, and port | Enable | `ServiceMonitor/metal3-ironic-prometheus-exporter`, `PrometheusRule/metal3-defaults`, and service port 9608 exist; removed on disable | P1 | F-19 |
| TC-IPE-042 (OCP-90682) | CMO scrape | Query `up{job="metal3-state"}` in platform Prometheus | `1`; a `baremetal_last_payload_timestamp_seconds` series (matched by `node_name`) whose value is newer than the metal3 pod's start exists for every deployed (provisioned or externally provisioned) BMH with a Redfish/iDRAC BMC address. `/shared` is an emptyDir, so an older payload comes from a previous pod; an instant query keeps returning such a series for up to 5 minutes after a rollout | P1 | F-20 |
| TC-IPE-043 (OCP-90683) | Default rule groups | List rules in Prometheus | `baremetal.health` and `baremetal.monitoring` groups loaded, including `BaremetalStaleMetrics` (`> 300`, for 5m, as loaded in Prometheus) | P1 | F-21 |
| TC-IPE-044 (OCP-91038) | Stale-metrics alert in-cluster | Prerequisite: at least one worker BMH (`provisioned`); SNO and compact clusters have none, so the hardware run uses the 3+1 topology (§11.1). Pick a provisioned Redfish BMH whose Machine has the worker role (a control-plane host replaced through the Machine API is also `provisioned`). Stop its collection by setting the `baremetalhost.metal3.io/detached` annotation (Ironic node removed; host keeps running). Wait up to 20 min. Remove the annotation. | `BaremetalStaleMetrics` fires for that host's `node_name` only (no newly firing alert for attached hosts); after re-attach the host returns to `OK`/`provisioned`, reports a `baremetal_last_payload_timestamp_seconds` newer than the re-attach time, and the alert resolves within 10 min. The fresh payload is required because the alert also clears when the series disappears | P1 | F-21, F-2 |
| TC-IPE-045 | Day-1 enablement | Install with exporter enabled through install-time manifests | Metrics available after install with no manual steps | P1 | F-18 |
| TC-IPE-046 (in OCP-88191) | Day-2 enablement does not disrupt BMHs | Wait up to 5 min for BMHs in a steady state (`provisioned`, `externally provisioned`, `available`, `ready`, `unmanaged`) that show operationalStatus `error` to recover (BMO reports `error` briefly after a metal3 rollout), then record the provisioning state and `operationHistory.inspect.start` of each steady BMH at `OK`. Hosts that are inspecting, provisioning, in error or detached are not tracked, because they cannot show whether IPE disrupted them. If no host is tracked, the check is skipped. Enable on the running cluster | Within 15 min of the metal3 rollout, every recorded BMH is present, back at its recorded provisioning state with operationalStatus `OK`, and stays there for 3 continuous minutes, so the check covers BMO re-registering hosts with the new Ironic; `inspect.start` unchanged (no re-inspection) | P1 | F-18 |
| TC-IPE-047 | Upgrade 5.0 → 5.1 with exporter enabled | Upgrade the cluster | Exporter stays enabled; async collection active. `/shared` is an emptyDir and the metal3 deployment uses `Recreate`, so series pause during the rollout and must resume within 2 intervals plus one scrape. Any label difference between 5.0 and 5.1 must match the documented one-time change from METAL-1657; label stability within 5.1 is checked across a metal3 pod restart with §6.2 | P1 | F-24 |
| TC-IPE-048 | RHACM hub federation | Managed cluster with Observability addon; add the IPE metrics to the allowlist (default or custom, as documented) | Hardware metrics can be queried in hub Grafana/Thanos with the `cluster` label; dashboards render | P1 | F-23 |
| TC-IPE-049 (OCP-91036) | Customization of the interval | 1) Read `spec.prometheusExporter.sensorCollectionInterval`. 2) Patch it to `59`. 3) Patch it to `120` (or `180` if already 120). 4) GET the metrics endpoint every 15 s and record each new value of `conductor_service_last_payload_timestamp_seconds` (Ironic sends a conductor payload at the start of every cycle, with or without nodes). | 1) `OS_SENSOR_DATA__INTERVAL` in `metal3-ironic` equals the spec value (60 if unset). 2) API rejects the patch (minimum 60); spec unchanged. 3) metal3 pod rolls out; env equals the new value. 4) Three consecutive values, each the new interval apart (-10 s/+30 s); both values are outside that band around the 160 s in `ironic.conf.j2`, so this shows the CR value, not the file, sets the cadence. `baremetal` ClusterOperator Available | P2 | F-22, F-4 |
| TC-IPE-050 | TLS / FIPS / IP families | Run TC-IPE-040..043 on FIPS-enabled, IPv6-only, and dual-stack clusters | All pass on FIPS and IPv4-primary dual-stack. **Known gap:** on IPv6-only and IPv6-primary clusters, expect `up{job="metal3-state"}` = 0, because `runironic-exporter` binds `0.0.0.0`, CBO sets no `FLASK_RUN_HOST`, and the pod uses `hostNetwork` (RK-13) | P2 | F-24 |
| TC-IPE-051 | Exporter security | Inspect the ServiceMonitor endpoint and reach 9608 from a non-monitoring pod and from the node network | Scrape uses CMO-managed TLS/auth; the endpoint does not serve unauthenticated clients; no BMC credentials in metrics or logs. **Known gap:** the ServiceMonitor currently has no TLS/auth and the metal3 pod uses `hostNetwork`, so 9608 serves plain HTTP on the node IP. This case is expected to fail until RK-11 is resolved. | P1 | F-19 |
| TC-IPE-052 (OCP-90726) | In-cluster BMC sensor collection | Prerequisite: at least one deployed BMH with a Redfish/iDRAC BMC address. Skip otherwise; TP sign-off requires a run that meets it. With IPE enabled: check that CBO set `SEND_SENSOR_DATA=true` in `metal3-ironic`; GET `metal3-state:9608/metrics` and record each deployed Redfish/iDRAC host's `baremetal_last_payload_timestamp_seconds` (if present); GET it again for up to 2 intervals plus 1 min | For at least one deployed Redfish/iDRAC host, the metrics endpoint shows a `baremetal_last_payload_timestamp_seconds` newer than the recorded value (or new) together with at least one Redfish sensor series for the same `node_name` (`baremetal_temperature_status`, `baremetal_power_status`, `baremetal_fan_status`, `baremetal_drive_status`, or `baremetal_temp_<context>_celsius`). None of the following pass on their own: a fresh timestamp without sensor series (IPE exports the timestamp even when the parser finds no sensors), a timestamp from an IPMI or other non-Redfish host, or a retained, unchanged series (IPE keeps serving a node's last payload). `ironic_*` process timings alone do not pass either. The e2e spec uses public interfaces only (the metrics endpoint, Prometheus, Kubernetes resources): Ironic log messages and IPE's notification files are implementation details that can change (CBO PR #683 review). Which path (sync or async) collected a node is checked in the component suite (§6.3.2) | P1 | F-1, F-17 |
| TC-IPE-053 (OCP-91037) | Disable default rules only | Patch `disableDefaultPrometheusRules=true`, then `false` | `true`: `PrometheusRule/metal3-defaults` deleted and its groups unloaded from CMO Prometheus; ServiceMonitor and port 9608 remain; `up{job="metal3-state"}` stays `1`; metal3 pod not restarted. `false`: rule recreated and groups reloaded | P2 | F-25 |
| TC-IPE-054 | IPMI BMH regression | Cluster with at least one deployed IPMI BMH (and a Redfish BMH where available); enable IPE; observe 3 intervals | The IPMI BMH keeps its provisioning state and operationalStatus; no sensor-collection errors or async-path errors for the IPMI node in the conductor logs; its metrics (if any) keep the pre-async behavior; Redfish hosts are unaffected | P2 | F-1, F-24 |

#### 6.3.5 Performance and scale

Run each scenario with the sync baseline (§6.2) and the 5.1 async image. **Timeouts:** the async path bounds the whole batch with `[sensor_data]wait_timeout` (default 300 s), and each BMC request is bounded by the Redfish client's HTTP timeout. "Per-request timeout" in this plan means the HTTP timeout; record both values for every run (RK-14). BMC latency profiles: **L0** = 0.2 s; **L1** = 2 s; **L2** = 5% of nodes **delayed**, plus 5% of nodes that never respond and **time out**. Use one fixed delay for both the baseline and async runs: 30 s, or half the lower of the two images' per-request timeouts if that is shorter, so both images face the same workload. Configure both images with the same per-request timeout and record the timeout used in each run. The L2 acceptance comparison is valid only with matched timeouts. If the baseline image cannot be set to match, run the acceptance comparison with a delay-only L2 profile (no time-out group), and report the mixed-timeout run separately for information. Excluding the time-out nodes is not enough: in the sync collector a timed-out request holds a shared worker and delays successful nodes. Record which nodes are in each group.

| TC ID | Title | Load | Metrics captured | Acceptance | Pri | Trace |
|---|---|---|---|---|---|---|
| TC-IPE-060 | Cycle duration vs node count | 50/100/250/500 nodes × L0/L1/L2 | Cycle duration: time from cycle start until every node's request has either completed or reached the configured timeout, taken from conductor logs and the emulator request log. A timed-out node may write no notification, so the last notification does not mark the end of the cycle. Also recorded: notification latency per successful node, and the number of nodes that failed or timed out | Async ≤ sync at L0; async ≥ 50% faster at L1/L2 at 250+ nodes (final threshold agreed with Dev); cycle duration < the 60 s interval set by CBO at 500 nodes/L1 (RK-10). At L2, the failed/timed-out nodes are exactly the nodes in the time-out group; every delayed node succeeds and writes a notification | P1 | F-8 |
| TC-IPE-061 | Conductor resource overhead | Same matrix | CPU (avg/p95), RSS, greenthreads/threads, open fds, DB connections | Overhead vs. collection off ≤ documented budget (required by R1 NFR); no monotonic growth over 24 h | P1 | F-7 |
| TC-IPE-062 | API latency under collection | 250 nodes/L2; run `baremetal node list/show` loop | p50/p95/p99 API latency | p95 within +20% of collection-off baseline | P1 | F-9 |
| TC-IPE-063 | Exporter scaling | 500 nodes | `/metrics` response time, payload size, series count, gunicorn worker CPU/RSS | Response < scrape timeout (default 10 s) with margin ≥ 50%; series/node recorded for capacity docs | P1 | F-10 |
| TC-IPE-064 | BMC load | Per node, 1 h | Requests/cycle, peak concurrent sessions per BMC | ≤ sync baseline; ≤ 1 concurrent session per BMC from sensor collection | P1 | F-12 |
| TC-IPE-065 | Soak | 250 nodes/L1, 72 h | All the above plus memory trend | No leaks (RSS slope ≈ 0), no stuck cycles, no OOMKill/restarts | P1 | F-7 |
| TC-IPE-066 | Real-hardware performance | Max available BoM servers (Dell XR8620t/XR8720t, HPE DL110 Gen11/12) | Cycle duration, BMC CPU/response (from BMC logs if available) | No BMC-side errors/throttling; matches virtual-BMC trends | P1 | F-8, F-12 |
| TC-IPE-067 | Federation contribution per cluster | SNO + compact cluster | Series and samples/s sent to the hub per node and per cluster | Recorded and handed to RHACM scale team for 3500-SNO extrapolation | P2 | F-13 |
| TC-IPE-068 | SNO footprint | SNO with exporter enabled | Added CPU/mem on SNO control plane | Within SNO platform budget (documented) | P1 | F-7 |

### 6.4 Automation strategy

- **Ginkgo e2e** (CBO repo `tests-extension/openshift/test/e2e/ironic_prometheus_exporter.go`): TC-IPE-040…047 and 049–054. CBO PR #683 covers 040–044, 046, 049, 052, and 053. See §6.4.1 for per-case status.
- **Component suite** (podman + sushy-tools, scripted in bash/pytest): TC-IPE-001…024, 035, and 036, running pre-merge on fork PRs. TC-IPE-030, 033, and 034 run on hardware.
- **Perf harness:** sushy-tools emulator farm, a latency/fault proxy, and Prometheus scraping the conductor host (node-exporter) and the exporter. Results stored per run for baseline comparison.
- **Manual:** hardware value comparison (TC-IPE-030), RHACM dashboards (TC-IPE-048), soak review.
- Test cases are registered in Polarion and linked to METAL-1671.

#### 6.4.1 E2E automation status

OTE runs each spec on its own, so the `[Serial]` container's `BeforeAll` and `AfterAll` run once per spec. They enable the exporter only if it was off and restore it afterwards; on a cluster installed with the exporter on, they change nothing.

First full run: every automated spec below passed on 2026-12-15 against a 5.1 nightly IPI cluster (3 control-plane + 2 worker Dell R650 hosts, `redfish-virtualmedia`, exporter off at the start), CBO PR #683 at `727a4c627`, and again after the metrics-endpoint rework at `a7d7f8a94`.

| TC | Ginkgo spec | Status | Notes |
|---|---|---|---|
| TC-IPE-040 | OCP-88191 | Automated | Checks the exporter container in the pod spec on enable and disable. On a cluster installed with the exporter on, the spec disables it first, tests the enable path, and restores it |
| TC-IPE-041 | OCP-88191 | Automated | Asserted in the enable and disable steps of OCP-88191. The separate OCP-90681 spec was removed because the container's `BeforeAll` already guaranteed what it checked; Polarion OCP-90681 stays, covered by OCP-88191 |
| TC-IPE-042 | OCP-90682 | Automated | Per-host check covers deployed Redfish/iDRAC BMHs; skipped when none exist. Hosts are matched with the §2.3.1 scheme list |
| TC-IPE-043 | OCP-90683 | Automated | |
| TC-IPE-044 | OCP-91038 | Automated | `Longduration`, `[Disruptive]`; detaches only hosts whose Machine has the worker role |
| TC-IPE-045 | — | Not automated | Needs an install-time Prow job with the exporter enabled (METAL-1670) |
| TC-IPE-046 | OCP-88191 | Automated | Folded into the Day-2 enable step, with the 3-minute hold window |
| TC-IPE-047 | — | Not automated | Needs pre-upgrade/post-upgrade hooks in an upgrade job (METAL-1670) |
| TC-IPE-049 | OCP-91036 | Automated | Interval only (the CR exposes no other collection setting); the cadence is read from `conductor_service_last_payload_timestamp_seconds` on the metrics endpoint |
| TC-IPE-050 | existing specs | CI config | Run 040–043 in FIPS, IPv6, and dual-stack lanes (METAL-1670) |
| TC-IPE-051 | — | Blocked | Expected to fail until RK-11 is decided; automate once the target behavior is agreed |
| TC-IPE-052 | OCP-90726 | Automated | Implements the §6.3.4 expected result through the metrics endpoint only. Skipped without a deployed Redfish/iDRAC BMH, so TP sign-off needs a lane that has one |
| TC-IPE-053 | OCP-91037 | Automated | |
| TC-IPE-054 | — | Not automated | Needs a CI lane with an IPMI (vbmc) BMH |

---

## 7. Item Pass/Fail Criteria

**Feature passes when:**

1. 100% of P1 test cases pass in the environment assigned to them:
   - **Virtual BMCs:** component and async cases (TC-IPE-001…024) and scale cases (TC-IPE-060…065). The hardware lab has only 3 servers per Dell model, so scale cases do not run on hardware.
   - **Prio 1 hardware (Dell XR8620t, XR8720t):** TC-IPE-030, 033, and 066, plus the P1 OpenShift integration cases (TC-IPE-040…052) on a cluster built from that hardware. TC-IPE-068 runs on an XR8620t SNO.
   - The integration cases also run in the virtual-media CI lanes (METAL-1670). A CI pass does not replace the hardware run.
   - TC-IPE-051 blocks sign-off only if PM decides that RK-11 must be fixed in this TP release (Open Question 7). If PM accepts the gap, 051 is recorded as a deferred P1 with an accepted bug and does not count against this criterion.
2. ≥ 95% of P2 test cases pass. Every failure has an accepted bug with a workaround or a deferral.
3. Performance acceptance (TC-IPE-060…068) is met, and the documented overhead and default intervals are published (R1 NFR).
4. No open Blocker/Critical bugs against TI-1…TI-5.
5. HPE (Prio 2) results are reported. Failures do not block sign-off unless they are crash/data-corruption class.

**An individual test case fails if** the observed result differs from the expected result, the conductor or exporter crashes or restarts without the test's steps causing it, or BMC credentials or other sensitive data appear in logs or metrics. Restarts that are part of a case's steps (for example TC-IPE-023, TC-IPE-040, TC-IPE-049) are judged against that case's expected result.

---

## 8. Suspension Criteria and Resumption Requirements

| Suspend when | Resume when |
|---|---|
| The async collection patches (R4/R5) are not merged into the openshift forks or not pinned in `requirements.cachito` | Pinned commit is available in a nightly 5.1 payload |
| The conductor crashes or deadlocks repeatedly in basic collection (TC-IPE-010) | A fix is merged and TC-IPE-010 passes |
| The BoM hardware lab is unavailable for more than 5 working days | Lab restored; virtual-BMC testing continues in the meantime |
| The CBO exporter enablement is broken in the payload | A payload with a fix is available |
| Perf environment instability (> 10% run-to-run variance at the baseline) | Environment stabilized and baseline re-captured |

---

## 9. Test Deliverables

- This test plan (`TP-OCPSTRAT-2645-v1.15`)
- Test case specifications in Polarion (linked to METAL-1671 / METAL-2013)
- Automated test code: Ginkgo e2e PRs, the component test suite, and the perf harness scripts
- Prow periodic job configuration (METAL-1670)
- Test execution logs and the Polarion test run
- Performance report: sync vs async comparison, overhead, recommended default interval and tuning guidance (input to OSDOCS-17339)
- Defect reports (OCPBUGS)
- Test summary report (IEEE 829 Test Summary Report) at feature sign-off

---

## 10. Testing Tasks

| # | Task | Depends on | Jira |
|---|---|---|---|
| T1 | Review the async spec (R3) and implementation (R4/R5); record config option names and defaults | — | METAL-2013 |
| T2 | Finalize the test plan; get approvals | T1 | METAL-2013 |
| T3 | Build the virtual-BMC and fault-injection environment | — | METAL-1672 |
| T4 | Implement and run the component suite on fork PRs | T3 | METAL-1672 |
| T5 | Implement the Ginkgo e2e cases; land CBO PR #683 coverage | T2 | METAL-1671, OCPBUGS-130526 |
| T6 | Add e2e to Prow periodics | T5 | METAL-1670 |
| T7 | Capture the sync performance baseline (same 5.1 image with `OS_SENSOR_DATA__ENABLE_ASYNC_COLLECTION=false`, §6.2) | T3 | — |
| T8 | Run 5.1 async performance and scale runs; write the perf report | T7, async merged | — |
| T9 | Hardware validation on the Dell/HPE BoM | Lab access | — |
| T10 | RHACM federation validation | 5.1 cluster + RHACM hub | — |
| T11 | Upgrade testing 5.0 → 5.1 | 5.1 payload | — |
| T12 | Review documentation | OSDOCS-17339 draft | OSDOCS-17339 |
| T13 | Test summary report and sign-off | All | METAL-2013 |

---

## 11. Environmental Needs

### 11.1 Hardware (from the R1 BoM)

| Vendor | Model | Priority | Qty (min) | Use |
|---|---|---|---|---|
| Dell | XR8620t | Prio 1 | 4 | Primary qualification: SNO, compact, and 3+1 (one worker BMH, needed by TC-IPE-044) |
| Dell | XR8720t | Prio 1 | 3 | Primary qualification |
| HPE | DL110 Gen 11 | Prio 2 | 1 | Secondary qualification |
| HPE | DL110 Gen 12 | Prio 2 | 1 | Secondary qualification |

Each server needs a recent BMC firmware (iDRAC 9/10, iLO 6/7).

### 11.2 Virtual / scale

- Hypervisor host(s) able to run 500 sushy-tools emulated Redfish BMCs (fake-system or libvirt-backed), plus a latency/fault-injection proxy.
- A standalone `ironic-image` deployment (podman) on a host comparable to an OCP control-plane node (8 vCPU / 32 GiB).
- An OCP 5.1 dev-scripts / IPI bare-metal environment with virtual-media BMCs.
- **Installation method:** all clusters under test are installed with IPI (dev-scripts for virtual BMCs, IPI bare metal for hardware). The RHACM cases (TC-IPE-048, 067) use IPI-installed managed clusters imported into the hub. ACM/ZTP-installed clusters are not covered; Telco tests their own deployment scenario on the hardware they use (Open Question 9).

### 11.3 Software

- OCP 5.1 nightly payloads (the sync baseline uses the same image with the async override, §6.2; the last nightly before ironic-image `5fdaa23` is a fallback); an OCP 5.0 GA payload for the upgrade case (TC-IPE-047).
- RHACM (version supported with OCP 5.1) with the Observability addon and S3-compatible object storage.
- Prometheus/Grafana for perf telemetry; `promtool`; `oc`, `baremetal` CLI; `curl`/`jq`.
- Polarion, Prow CI access.

---

## 12. Responsibilities

| Role | Person | Responsibility |
|---|---|---|
| QA contact / test lead | Jad Haj Yahya | Plan, test design, execution, reporting, sign-off recommendation |
| Feature assignee | Eduardo Terrell Ferrari Otubo | Feature delivery, triage coordination |
| Architect | Iury Gregory Melo Ferreira | Async design clarification, perf acceptance thresholds |
| Upstream Ironic dev | Dmitry Tantsur (spec), Ironic team | Defect fixes in ironic/sushy/IPE |
| Product manager | Michal Zasepa | Scope decisions, acceptance of deferrals |
| Docs | Avani Bhatt | Documentation of defaults, overhead, customization (OSDOCS-17339) |
| Product Ops Eng | Derrick Ornelas | Supportability review |
| RHACM Observability | TBD | Hub-side federation and scale validation |

---

## 13. Staffing and Training Needs

- 1 QE engineer (full-time during execution), plus a perf/scale engineer for about 2 weeks of runs.
- Training and familiarization:
  - The async collection design (R3).
  - sushy-tools emulator and fault injection.
  - Redfish `$expand`.
  - RHACM Observability allowlist configuration.
  - PromQL for cardinality analysis.

---

## 14. Schedule

Dates follow the OCP 5.1 release milestones. Adjust when the 5.1 dates are final.

| Milestone | Entry condition | Activities |
|---|---|---|
| M1 — Plan approved | T1 done | T2 |
| M2 — Environment ready | Lab + virtual BMC farm | T3, T7 |
| M3 — Pre-merge testing | Async PRs in review (METAL-1965/1966 in Code Review) | T4 |
| M4 — Feature complete (5.1 FF) | Async merged + pinned in `requirements.cachito` | T5, T6, T8, T9 |
| M5 — Integration / upgrade | 5.1 nightly with CBO changes | T10, T11 |
| M6 — Code freeze | — | Regression of P1 suite, T12 |
| M7 — TP sign-off | All exit criteria met | T13 |

---

## 15. Risks and Contingencies

| # | Risk | Likelihood | Impact | Mitigation / contingency |
|---|---|---|---|---|
| RK-1 | Async patches (R4/R5) land late in 5.1 | Med | High | Run pre-merge on PR builds; escalate to PM for a scope decision at FF |
| RK-2 | Perf overhead budget not defined in R1 | High | High | Agree on numeric thresholds with the architect before M4. Until then these thresholds are provisional: TC-IPE-060/061, TC-IPE-066 ("matches virtual-BMC trends"), and TC-IPE-068 ("SNO platform budget") |
| RK-3 | Limited BoM hardware quantity | Med | Med | Use virtual BMCs for scale; use hardware for correctness and BMC-side behavior |
| RK-4 | BMC firmware differences cause inconsistent sensor sets | Med | Med | Record firmware versions in results |
| RK-5 | Async concurrency overloads BMCs (iDRAC session limits) | Med | High | TC-IPE-019/064 cap concurrency; verify ≤ 1 session per BMC; tune defaults |
| RK-6 | RHACM hub cardinality grows with many SNOs | Med | Med | Provide per-cluster series counts (TC-IPE-067); recommend an allowlist subset |
| RK-7 | Priority conflict in R1: the text names Dell and HPE both as Prio 1, the BoM lists HPE as Prio 2 | — | Low | This plan follows the BoM (HPE = Prio 2); PM to confirm |
| RK-8 | RHACM federation might be in 5.1 scope or might only be regression from OCPSTRAT-3074 | — | Med | Treated as P1 regression (TC-IPE-048); PM to confirm |
| RK-9 | Eventlet-to-threading/asyncio changes in Ironic interact with gunicorn/IPE | Low | Med | Covered by component soak (TC-IPE-065) |
| RK-10 | CBO sets `sensorCollectionInterval` to 60 s (default and minimum), while the `ironic-image` guidance says the interval must not go below 120 s. **Decision (architect, 2026-12-07): keep 60 s, a telco requirement.** The remaining risk is higher BMC load and cycle overlap than the 160 s rendered default assumes. | Med | High | Run TC-IPE-018/060/064 at 60 s. Docs (OSDOCS-17339) must state the 60 s OCP default. |
| RK-11 | The IPE metrics endpoint is unauthenticated plain HTTP on the control-plane host network (port 9608), and the ServiceMonitor defines no TLS/auth | High | Med | ironic-image (`5fdaa23`) can already serve the exporter over TLS (`IRONIC_PROMETHEUS_EXPORTER_TLS_SETUP`), but CBO does not set it. Raise an OCPBUGS/RFE for CBO to enable exporter TLS, add authentication (for example kube-rbac-proxy), and add matching TLS/bearer-token settings to the ServiceMonitor. Architect decision (Open Question 7): acceptable for TP; the GA epic will fix it, either by moving IPE into Ironic or by adding authentication. Until then TC-IPE-051 is a deferred P1, pending PM agreement under §7. |
| RK-12 | IPE never deletes the notification file of a deleted node, so its last `baremetal_last_payload_timestamp_seconds` stays exposed. `BaremetalStaleMetrics` then keeps firing for a deleted host until the metal3 pod restarts (and `/shared` is emptied), and the directory grows with node churn | Med | Med | Confirm with Dev and file a bug if confirmed; TC-IPE-036 measures the growth; document the workaround in OSDOCS-17339 |
| RK-13 | The exporter binds `0.0.0.0` (`runironic-exporter`) and CBO sets no `FLASK_RUN_HOST`, so on IPv6-only or IPv6-primary clusters nothing listens on the scraped address | Med | Med | File a bug for CBO to set an IPv6-capable bind address; TC-IPE-050 records the gap |
| RK-14 | `[sensor_data]wait_timeout` defaults to 300 s, and the upstream help says it should be less than the interval, but the OCP interval is 60 s. A BMC that never responds can hold the async batch until `wait_timeout` unless the Redfish HTTP timeout is shorter, stretching a cycle past the interval | Med | High | TC-IPE-012/018 measure cycle length with a non-responding BMC; ask Dev whether downstream should set `wait_timeout` below the interval (Open Question 11) |

---

## 16. Approvals

| Role | Name | Signature | Date |
|---|---|---|---|
| QE Lead | Jad Haj Yahya | | |
| Engineering (Assignee) | Eduardo Terrell Ferrari Otubo | | |
| Architect | Iury Gregory Melo Ferreira | | |
| Product Manager | Michal Zasepa | | |

---

### Appendix A — Requirements Traceability Matrix

| Requirement (R1) | Test cases |
|---|---|
| FR: IPE collects metrics from Redfish BMCs | TC-IPE-010, 030, 042, 052 |
| FR: Dell/HPE validation (Prio 1/2) | TC-IPE-030, 066 |
| FR: Metrics can be queried from the RHACM hub | TC-IPE-048, 067 |
| FR: Default config works out of the box | TC-IPE-001, 002, 040, 045, 052 |
| FR: User customization of collection | TC-IPE-005, 006, 049, 053 |
| NFR: Performance (minimal overhead, documented defaults) | TC-IPE-015…019, 060…066, 068 |
| NFR: Scalability (hundreds/thousands of nodes, many clusters) | TC-IPE-060, 063, 067 |
| NFR: Usability (RHACM UI) | TC-IPE-048 |
| NFR: Maintainability / extensibility | Code review of R4/R5; TC-IPE-020 (`$expand` fallback) |
| 5.1 scope: asynchronous collection | TC-IPE-010…024 |
| Non-Redfish driver regression | TC-IPE-024, 054 |
| METAL-1657 stable labels | TC-IPE-033, 034, 047 |
| METAL-1753 log noise | TC-IPE-012, 035 |
| METAL-1646 `$expand` | TC-IPE-020 |
| OCPBUGS-130526 e2e gap | TC-IPE-041, 042, 043 |
| CBO `sensorCollectionInterval` / `disableDefaultPrometheusRules` | TC-IPE-049, 053 |
| Exporter endpoint security | TC-IPE-051 (blocked, RK-11) |

### Appendix B — Open Questions (resolve before M4)

1. ~~What are the exact config option names and defaults for async concurrency and per-request timeout?~~ **Resolved (R15):** `enable_async_collection` (default `false` upstream, `true` in ironic-image), `async_workers` (default 200), and `wait_timeout` (default 300 s), which bounds the async batch. There is no separate per-request option; the BMC request timeout comes from the Redfish client.
2. What is the numeric overhead budget (CPU/mem on the conductor, per-node BMC requests), the SNO footprint budget (TC-IPE-068), the hardware-vs-virtual tolerance (TC-IPE-066), and the recommended default interval for the documentation? Architect (2026-12-07): no earlier numbers exist; the first performance runs (T7/T8) produce them, and thresholds are agreed from those results before M4.
3. ~~Is the customization mechanism exposed through the CBO `Provisioning` CR, or only through `OS_` overrides?~~ **Resolved:** the CR exposes `sensorCollectionInterval` (min 60, default 60) and `disableDefaultPrometheusRules`. Other collection settings are not exposed through the CR.
4. Are the hardware metrics in the default RHACM Observability allowlist, or must users add a custom allowlist?
5. ~~Should nodes in maintenance mode be excluded from collection?~~ **Resolved by baseline behavior:** Ironic always skips maintenance nodes and has no option to include them. The async path also skips maintenance nodes (R15).
6. ~~Should the OCP default and minimum `sensorCollectionInterval` stay at 60 s, or be raised to match the ≥120 s `ironic-image` guidance and the 160 s rendered default?~~ **Resolved (architect):** keep 60 s; this is a telco feature and telco requires 60 s (RK-10).
7. ~~Is the unauthenticated, host-network IPE endpoint acceptable for this TP release, and must it be fixed before the async collection goes GA?~~ **Resolved (architect, 2026-12-07):** acceptable for TP; the GA epic will fix it, either by moving IPE into Ironic or by adding authentication (RK-11). TC-IPE-051 is a deferred P1 for TP, pending PM agreement under §7.
8. ~~Does the 5.1 async implementation log a message that names each node on the async path?~~ **Resolved (R15):** yes, `Node <node> queued for async sensor data collection` at DEBUG; async failures log `Failed to get async sensor data for node <node>`.
9. ~~Must this release also be validated on ACM/ZTP-installed clusters, or is IPI enough?~~ **Resolved (architect):** verify in IPI; Telco tests with their hardware in their scenario (§5). PM and the Ironic lead to confirm.
10. ~~Does `enable_async_collection=false` keep a supported sync path in 5.1 builds?~~ **Resolved (architect):** yes; an `OS_SENSOR_DATA__ENABLE_ASYNC_COLLECTION=false` override puts all collection on the sync path (§6.2).
11. Should downstream set `[sensor_data]wait_timeout` below the 60 s interval, as the upstream help recommends? (RK-14)
