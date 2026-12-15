# Level Test Plan: Fast Out-of-Band Inspection

| | |
|---|---|
| Document identifier | CBO-LTP-METAL-1784 |
| Standard | IEEE 829-2008, Level Test Plan |
| Test level | System test of Bare Metal Operator inspection on OpenShift |
| Version | 1.2 |
| Date | 2026-12-15 |
| Epic | [METAL-1784](https://redhat.atlassian.net/browse/METAL-1784) |
| Tracking ticket | [METAL-2015](https://redhat.atlassian.net/browse/METAL-2015) |
| Parent feature | [OCPSTRAT-3566](https://redhat.atlassian.net/browse/OCPSTRAT-3566) |
| Target release | openshift-5.1 |

This plan is the [METAL-2015](https://redhat.atlassian.net/browse/METAL-2015) test plan. Steeve Goveas wrote that plan, and it is under review in [cluster-baremetal-operator#692](https://github.com/openshift/cluster-baremetal-operator/pull/692) at `test-plans/5.1/fast-OOB-inspection.md`. This file keeps those requirement and case identifiers. It uses the same level-test-plan sections and the same `docs/test-plans/` location as [METAL-1947](METAL-1947-test-plan.md). METAL-2015 section 18 already names `docs/test-plans/` as the place to store the plan. Pull request 692 stays the review of the METAL-2015 plan.

The case identifiers below are the METAL-2015 identifiers (`TC-FUNC-*`, `TC-DEPLOY-*`, `TC-INTEROP-*`, `TC-NFR-*`, `TC-OPS-*`, `TC-NEG-*`, `TC-REG-*`). Polarion ids are recorded on the automated tests after those work items exist, the same way METAL-1947 records its Polarion ids.

## 1. Introduction

### 1.1 Scope

Fast out-of-band inspection adds `spec.inspectionMode: fast` on a `BareMetalHost`. Ironic collects inventory through the host's Redfish BMC and does not boot the Ironic Python Agent inspection ramdisk. The inventory is stored on the host status and in a `HardwareData` object with the same name as the host. When `inspectionMode` is unset, agent inspection remains the default.

In scope, from METAL-2015:

- Fast inspection through the Redfish API for a `BareMetalHost`.
- Hardware inventory collection without booting a payload on the target machine.
- The one-minute goal when BMC responses are nominal, with exceptions recorded when they are not.
- Inventory fields that agent inspection collects, when Redfish exposes them in a vendor-neutral way.
- Re-inspection while `inspectionMode` stays `fast`.
- Use of fast inspection as an alternative to agent inspection.
- Dell and HPE BMC compatibility.

Out of scope, from METAL-2015:

- A non-Redfish inspection implementation, other than the admission check that IPMI cannot select fast mode.
- OEM-specific Redfish fields and vendor-proprietary extensions.
- Full parity with agent inspection for data that only the ramdisk can see.
- Changes to the IPI installation flow.
- GPU discovery. METAL-2015 records that no enterprise GPU hardware is available.
- CPU socket count. That field is [METAL-2041](https://redhat.atlassian.net/browse/METAL-2041).

### 1.2 References

- [OCPSTRAT-3566](https://redhat.atlassian.net/browse/OCPSTRAT-3566), feature requirements and acceptance criteria.
- [METAL-1784](https://redhat.atlassian.net/browse/METAL-1784), implementation epic.
- [METAL-2015](https://redhat.atlassian.net/browse/METAL-2015), this test plan.
- [cluster-baremetal-operator#692](https://github.com/openshift/cluster-baremetal-operator/pull/692), the METAL-2015 plan review.
- [metal3-io/baremetal-operator inspection e2e](https://github.com/metal3-io/baremetal-operator/blob/main/test/e2e/inspection_test.go), including fast inspection, no-ramdisk evidence, and re-inspection.
- [BareMetalHost inspect annotation](https://github.com/metal3-io/baremetal-operator/blob/main/docs/inspectAnnotation.md).
- IEEE Std 829-2008, IEEE Standard for Software and System Test Documentation.

### 1.3 Test overview

System tests live in `tests-extension/openshift/test/e2e/fast_inspection.go`. They cover the METAL-2015 cases marked automated in section 2.2. The remaining METAL-2015 cases stay in this plan and are manual or are not run by this suite. That split is the same one used by the METAL-1947 plan: the document lists every case, and the Go tests implement the automated rows.

The Level0 test runs on bare-metal CI. It uses server-side dry runs, so it does not change a stored host. It checks that fast mode is accepted on a Redfish, iDRAC, or iLO5 host, that an invalid mode is rejected, that fast mode together with `inspect.metal3.io: disabled` is rejected, and that an `ipmi://` host is rejected. It then reads `HardwareData` for a provisioned host whose `inspectionMode` is unset or `agent`. It skips when the cluster has no Redfish, iDRAC, or iLO5 host.

The disruptive test runs when the cluster has an unconsumed host with `spec.inspectionMode: fast` and a Redfish, iDRAC, or iLO5 address. `FAST_INSPECTION_BMH` selects the host for the Dell run and again for the HPE run. The test checks the initial inspection, the inventory METAL-2015 requires when Redfish returns it, the no-boot evidence used by the upstream e2e, and re-inspection after `HardwareData` is deleted.

## 2. Details

### 2.1 Test items

| Identifier | Item |
|---|---|
| TI-API | `BareMetalHost.spec.inspectionMode` admission and driver validation |
| TI-BMO | Bare Metal Operator inspection state machine |
| TI-IRONIC | Ironic out-of-band inspection through Redfish |
| TI-BMH | `BareMetalHost` status, operation history, error, and annotation handling |
| TI-HD | `HardwareData.spec.hardware` inventory |
| TI-DELL | Dell BMC using `idrac-virtualmedia` or `idrac-redfish` |
| TI-HPE | HPE BMC using `redfish-virtualmedia`, `ilo5-virtualmedia`, or `ilo5-redfish` |

`ilo5-virtualmedia` and `ilo5-redfish` are included because those drivers use the Redfish inspect interface. A Dell result still counts only for `idrac-virtualmedia` or `idrac-redfish`.

### 2.2 Test traceability

These are the METAL-2015 case identifiers.

| Case | Requirement | Item | Execution | Automated by |
|---|---|---|---|---|
| TC-FUNC-01 | Fast inspection completes within 1 minute when BMC responses are nominal | TI-BMH, TI-IRONIC | Duration recorded; the 1 minute goal is judged in the lab | Disruptive |
| TC-FUNC-02 | Fast inspection does not boot a payload | TI-BMH, TI-HD | Automated for empty hostname and NIC IPs; BMC console check is manual | Disruptive, in part |
| TC-FUNC-03 | CPU information collected through Redfish | TI-HD | Automated for count; architecture and model logged when present | Disruptive |
| TC-FUNC-04 | Memory capacity collected through Redfish | TI-HD | Automated | Disruptive |
| TC-FUNC-05 | Network interfaces collected through Redfish | TI-HD | Automated for at least one NIC; name, masked MAC, model, speed, and PCI address logged when present | Disruptive |
| TC-FUNC-06 | Storage devices collected through Redfish | TI-HD | Logged when present; disk type and rotational are not pass criteria | Disruptive |
| TC-FUNC-07 | System vendor information collected through Redfish | TI-HD | Logged when present | Disruptive |
| TC-FUNC-08 | Firmware information collected through Redfish | TI-HD | BIOS fields logged from `HardwareData` when present; `HostFirmwareComponents` comparison is manual | Disruptive, in part |
| TC-FUNC-09 | Re-inspection keeps fast mode | TI-BMO, TI-BMH, TI-API | Automated, including the dry-run rejection of `inspect.metal3.io: disabled` together with fast mode | Level0 and disruptive |
| TC-FUNC-10 | A user can select fast inspection | TI-API | Automated dry-run accept of `fast` and reject of `banana` | Level0 |
| TC-FUNC-11 | `HardwareData` schema is populated | TI-HD | Automated for CPU count, memory, and at least one NIC | Disruptive |
| TC-FUNC-12 | Inspection state is visible on the BareMetalHost | TI-BMO, TI-BMH | Automated | Disruptive |
| TC-DEPLOY-01 | Fast inspection on a multi-node cluster | TI-BMH | Not run by this suite | — |
| TC-DEPLOY-02 | Fast inspection on a compact cluster | TI-BMH | Not run by this suite | — |
| TC-DEPLOY-03 | Fast inspection on single-node OpenShift | TI-BMH | Not run by this suite | — |
| TC-INTEROP-01 | Fast inspection is an alternative to agent inspection | TI-API, TI-HD | Automated for the default agent path remaining readable | Level0, in part |
| TC-INTEROP-02 | Fast inspection with the existing provision workflow | TI-BMO | Not run by this suite | — |
| TC-NFR-PERF-01 | Inspection completes within 1 minute | TI-BMH | Same result as TC-FUNC-01 | Disruptive |
| TC-NFR-PERF-02 | A slow BMC at 0.5 seconds per response finishes within 3 minutes | TI-IRONIC | Manual | — |
| TC-NFR-PERF-03 | Duration compared with agent inspection | TI-BMH | Not run by this suite | — |
| TC-NFR-REL-01 | A BMC timeout is handled without crashing | TI-BMO | Not run by this suite | — |
| TC-NFR-REL-02 | Transient Redfish failures are retried | TI-IRONIC | Not run by this suite | — |
| TC-NFR-REL-03 | Incomplete Redfish data does not corrupt the host | TI-HD | Covered with TC-NEG-04 for omitted optional fields | Disruptive, in part |
| TC-NFR-COMPAT-01 | Dell compatibility | TI-DELL | Lab execution | Disruptive |
| TC-NFR-COMPAT-02 | HPE compatibility | TI-HPE | Lab execution | Disruptive |
| TC-NFR-COMPAT-03 | Redfish 1.6, 1.8, and 1.10 | TI-IRONIC | Manual | — |
| TC-NFR-SEC-01 | BMC credential storage | TI-API | Not run by this suite | — |
| TC-NFR-SEC-02 | TLS certificate verification | TI-API | Not run by this suite | — |
| TC-NFR-USE-01 | Admission errors name the rejected configuration | TI-API | Automated for the contradictory annotation and the IPMI driver | Level0 |
| TC-NFR-USE-02 | Inspection status is reported | TI-BMH | Automated | Disruptive |
| TC-OPS-01 | Failure troubleshooting workflow | TI-BMO | Not run by this suite | — |
| TC-OPS-02 | BMC connectivity diagnostics | TI-BMO | Not run by this suite | — |
| TC-OPS-03 | Inspection metrics | TI-BMO | Not run by this suite | — |
| TC-OPS-04 | Failure logging | TI-BMO | Not run by this suite | — |
| TC-NEG-01 | OEM-specific fields are not required | TI-HD | Automated by not asserting OEM fields | Disruptive |
| TC-NEG-02 | A non-Redfish protocol cannot use fast inspection | TI-API | Automated for `ipmi://` | Level0 |
| TC-NEG-03 | The IPI install flow is unchanged | TI-BMO | Not run by this suite | — |
| TC-NEG-04 | Missing Redfish fields do not block inspection | TI-HD | Automated for optional inventory | Disruptive |
| TC-REG-01 | Agent inspection still works when the mode is unset | TI-HD | Automated | Level0 |
| TC-REG-02 | Provisioning after fast inspection | TI-BMO | Not run by this suite | — |
| TC-REG-03 | Provisioning after agent inspection | TI-BMO | Not run by this suite | — |
| TC-REG-04 | The host returns to `available` through the inspection states | TI-BMO | Automated | Disruptive |
| TC-REG-05 | An existing `HardwareData` object remains readable | TI-HD | Automated with TC-REG-01 | Level0 |

The automated tests are:

- `Author:snaoum-High-METAL-1784-Validate fast inspection API and agent inspection regression [Level0]`
- `Author:snaoum-High-METAL-1784-Inspect and re-inspect a host using fast out-of-band inspection [Serial][Disruptive]`

METAL-2015 marks TC-OPS-03 as a gap and TC-OPS-01, TC-OPS-02, and TC-OPS-04 as partial. They stay in the table so the coverage map is unchanged. METAL-2015 also says deployment testing focuses on BMC and hardware variation, so TC-DEPLOY-01, TC-DEPLOY-02, and TC-DEPLOY-03 are not separate executions.

### 2.3 Features to be tested

- `inspectionMode: fast` accepted on an existing Redfish, iDRAC, or iLO5 host by a server-side dry-run patch (TC-FUNC-10). The Level0 test skips when no such host exists.
- A value outside `disabled`, `agent`, and `fast` rejected by the API (TC-FUNC-10).
- `inspect.metal3.io: disabled` together with fast mode rejected with `inspect.metal3.io annotation and inspectionMode field have contradicting values` (TC-FUNC-09, TC-NFR-USE-01).
- A dry-run create with `ipmi://192.0.2.1` and fast mode rejected with `BMC driver ipmi does not support fast (out-of-band) inspection` (TC-NEG-02).
- A provisioned host whose `inspectionMode` is unset or `agent` still has readable `HardwareData` (TC-REG-01, TC-REG-05, TC-INTEROP-01). A host inspected with `fast` does not satisfy this check.
- Initial fast inspection reaches `available` with an empty `status.errorMessage` and a populated inspection start and end (TC-FUNC-12, TC-REG-04).
- The inspection duration is recorded for the one-minute goal (TC-FUNC-01, TC-NFR-PERF-01). The suite does not fail only because the duration is over 60 seconds. The API does not show the time of each BMC response, and the lab has no per-request probe.
- `HardwareData` has a CPU count greater than zero, memory greater than zero, and at least one NIC (TC-FUNC-03, TC-FUNC-04, TC-FUNC-05, TC-FUNC-11).
- CPU architecture and model; NIC name, masked MAC, model, speed, and PCI address; disk size, vendor, and model; system manufacturer and product; and BIOS vendor, version, and date are logged when Redfish supplies them (TC-FUNC-03, TC-FUNC-05, TC-FUNC-06, TC-FUNC-07, TC-FUNC-08). Serial numbers are not written to the log.
- Disk `type` and `rotational` are recorded and are not pass criteria. Some BMC data classifies SSDs as rotational HDDs.
- Hostname and every NIC IP stay empty on the BareMetalHost status and on `HardwareData` (TC-FUNC-02). The inspection ramdisk fills those fields. A manual BMC console check can be attached to the same case.
- After `HardwareData` is deleted and an empty `inspect.metal3.io` annotation is set, the host returns to `available`, the annotation is removed, `inspectionMode` stays `fast`, and the new inspection start is not before the previous end (TC-FUNC-09). The case passes when that new operation is already `available` before a poll sees `inspecting`.
- The same disruptive test on the qualified Dell host and the qualified HPE host (TC-NFR-COMPAT-01, TC-NFR-COMPAT-02).

### 2.4 Features not to be tested by this suite

These METAL-2015 cases stay in section 2.2. This suite does not execute them:

- TC-DEPLOY-01, TC-DEPLOY-02, and TC-DEPLOY-03. Inspection is a host-to-BMC operation. METAL-2015 says to test BMC and hardware variation rather than cluster topology.
- TC-NFR-PERF-02. The lab cannot inject a 0.5-second BMC response.
- TC-NFR-PERF-03. A duration comparison with agent inspection.
- TC-NFR-REL-01 and TC-NFR-REL-02. Injected BMC timeouts and transient faults.
- TC-NFR-COMPAT-03. A Redfish 1.6, 1.8, and 1.10 matrix beyond the firmware on the Dell and HPE lab hosts.
- TC-NFR-SEC-01 and TC-NFR-SEC-02. Credential storage and the TLS certificate matrix are existing BareMetalHost behavior.
- TC-OPS-01, TC-OPS-02, TC-OPS-03, and TC-OPS-04. Operational troubleshooting, diagnostics, metrics, and log review.
- TC-INTEROP-02, TC-REG-02, and TC-REG-03. Provisioning a host after inspection.
- TC-NEG-03. An IPI reinstall.
- GPU inventory, and CPU socket count from METAL-2041.
- A pass/fail assertion on disk type or rotational status.

### 2.5 Approach

The Level0 test selects an existing host whose BMC address begins with `redfish`, `idrac`, or `ilo5` and whose `inspect.metal3.io` annotation is not `disabled`. Every admission call uses `--dry-run=server`. The IPMI case creates a generated host with the selected host's credentials reference, a boot MAC, `online: false`, and `ipmi://192.0.2.1`. That object is not stored.

The regression read searches provisioned hosts whose `inspectionMode` is unset or `agent` until one has non-null `HardwareData.spec.hardware`. It does not request re-inspection and it does not reboot a machine.

The disruptive test selects a host only when `inspectionMode` is `fast`, `consumerRef` is absent, and the driver scheme begins with `redfish`, `idrac`, or `ilo5`. Set `FAST_INSPECTION_BMH` to run one named host. A name that is missing or ineligible fails the test. When the variable is unset, the test uses the first qualifying host and skips when none exists. Run it once for the Dell host and once for the HPE host.

Polling uses a two-second interval. If the first inspection finished before polling started, the populated start and end times are the state evidence. Re-inspection deletes `HardwareData` and sets `inspect.metal3.io` to an empty value, which is the upstream baremetal-operator e2e procedure. Re-inspection passes when the host is `available` and the new start is not before the previous end.

No cleanup patch is required after a successful re-inspection. The operator removes the annotation and recreates `HardwareData`, and the mode stays `fast`. The host stays unconsumed.

### 2.6 Item pass/fail criteria

The feature passes when every automated case in section 2.2 has passed or has an agreed skip, and the manual rows have a recorded lab result or an agreed deferral on METAL-2015.

The Level0 test passes when fast mode is accepted, `banana` is rejected, the contradictory annotation is rejected with the contradicting-values error, the IPMI create is rejected with the unsupported-driver error, and one provisioned agent-mode host has `HardwareData`. It skips when the cluster has no Redfish, iDRAC, or iLO5 host.

The disruptive test passes when the host reaches `available` with an empty error, CPU count and memory are positive, at least one NIC exists, hostname and every NIC IP are empty, the duration is recorded, and re-inspection returns to `available` with a new start that is not before the previous end. Optional Redfish fields that the BMC omits do not fail the test. A nonempty hostname or NIC IP fails TC-FUNC-02. A Dell or HPE result counts only for the driver schemes in section 2.1.

A skip of the disruptive test is allowed when no unconsumed fast-mode host exists. That skip does not close TC-NFR-COMPAT-01 or TC-NFR-COMPAT-02. Those two cases still need the Dell run and the HPE run.

### 2.7 Suspension criteria and resumption requirements

Stop the disruptive test when the selected host is consumed, its BMC is unreachable, the BareMetalHost or `HardwareData` CRDs are unavailable, or another operation changes that host during inspection.

Resume after the host is unconsumed, BMC access is restored, the operator is healthy, and the host is ready to inspect or has finished its initial fast inspection. Do not use a control-plane or provisioned host for this case.

### 2.8 Test deliverables

- This plan, carrying the METAL-2015 case identifiers.
- The system tests in `tests-extension/openshift/test/e2e/fast_inspection.go`.
- Level0 CI results.
- One disruptive Dell result and one disruptive HPE result, including driver, server model, firmware or Redfish version when the BMC reports it, both durations, and the optional inventory that was returned.
- Defects filed from the run, on the feature, the plan, or the automation.
- A result against [METAL-2015](https://redhat.atlassian.net/browse/METAL-2015) for the manual rows.

### 2.9 Test case outline

#### TC-FUNC-01 and TC-NFR-PERF-01 Duration

Input: the disruptive host from section 2.5.

Expected result: `status.operationHistory.inspect.start` and `end` are set, and the log contains the duration. The one-minute goal is evaluated from that duration together with the lab's BMC conditions. The automated test does not fail only because the duration exceeds 60 seconds.

#### TC-FUNC-02 No payload boot

Automated input: the host after fast inspection.

Automated expected result: hostname and every NIC IP are empty on the BareMetalHost hardware status and on `HardwareData`.

Manual addition from METAL-2015: BMC, console, or system-event evidence that the machine did not boot a payload. Attach that evidence to the same case when the lab collects it.

#### TC-FUNC-03 through TC-FUNC-08 and TC-FUNC-11 Inventory

Input: `HardwareData` for the disruptive host.

Expected result: CPU count is greater than zero, memory is greater than zero, and at least one NIC exists. Architecture, model, NIC identity, disk size and description, system vendor, and BIOS fields are logged when present. Clock speed and a `HostFirmwareComponents` comparison are manual notes on TC-FUNC-03 and TC-FUNC-08. Missing optional fields do not fail the case (TC-NEG-04, TC-NFR-REL-03). OEM fields are not required (TC-NEG-01).

#### TC-FUNC-09 Re-inspection

Input: the available host from the initial inspection, plus one Level0 dry-run that sets fast mode and `inspect.metal3.io: disabled` together.

Steps for the live host:

1. Save the first inspection end time.
2. Delete the host's `HardwareData`.
3. Set `inspect.metal3.io` to an empty value.
4. Wait until the host is `available` and the inspection start is not before the saved end.

Expected result: the dry-run is rejected with the contradicting-values error. The live host stays on `inspectionMode: fast`, the annotation is gone, the error is empty, and the recreated inventory meets TC-FUNC-11 and TC-FUNC-02.

#### TC-FUNC-10 Select fast inspection

Input: a server-side dry-run patch to `inspectionMode: fast`, then a dry-run patch to `inspectionMode: banana`.

Expected result: `fast` is accepted and `banana` is rejected. The stored host does not change.

#### TC-FUNC-12 and TC-REG-04 State

Input: the disruptive host.

Expected result: the test observes `inspecting`, or a completed inspection whose start and end are already set, and the host is then `available`.

#### TC-NFR-USE-01 and TC-NEG-02 Admission errors

Input: the contradictory dry-run from TC-FUNC-09, and a dry-run create with `ipmi://192.0.2.1`.

Expected result: the outputs contain the contradicting-values substring and `BMC driver ipmi does not support fast (out-of-band) inspection`.

#### TC-REG-01, TC-REG-05, and TC-INTEROP-01 Agent regression

Input: a provisioned host whose `inspectionMode` is unset or `agent`.

Expected result: its `HardwareData.spec.hardware` is non-null. The test does not re-inspect that host.

#### TC-NFR-COMPAT-01 and TC-NFR-COMPAT-02 Hardware compatibility

Input: one Dell host with `idrac-virtualmedia` or `idrac-redfish`, and one HPE host with `redfish-virtualmedia`, `ilo5-virtualmedia`, or `ilo5-redfish`. Set `FAST_INSPECTION_BMH` to each name in turn.

Expected result: TC-FUNC-01 through TC-FUNC-12 pass on each host. The result records the driver, model, and the inventory the BMC returned.

#### TC-NFR-PERF-02 Slow BMC

Input: a BMC whose responses are about 0.5 seconds, when the lab can produce that condition.

Expected result: inspection completes within 3 minutes. This suite does not inject that latency.

#### TC-NFR-COMPAT-03 Redfish versions

Input: the Redfish version reported by the Dell host and the HPE host.

Expected result: the version is recorded. A separate 1.6, 1.8, and 1.10 matrix is manual.

#### Cases not run by this suite

TC-DEPLOY-01, TC-DEPLOY-02, TC-DEPLOY-03, TC-INTEROP-02, TC-NFR-PERF-03, TC-NFR-REL-01, TC-NFR-REL-02, TC-NFR-SEC-01, TC-NFR-SEC-02, TC-OPS-01, TC-OPS-02, TC-OPS-03, TC-OPS-04, TC-NEG-03, TC-REG-02, and TC-REG-03 stay in section 2.2 with the execution METAL-2015 gave them. This Go suite does not add steps for them. Their disposition is recorded on METAL-2015.

## 3. Test management

### 3.1 Planned activities

1. Confirm the payload includes `spec.inspectionMode: fast`.
2. Run the Level0 test on a bare-metal cluster.
3. Run the disruptive test with `FAST_INSPECTION_BMH` set to the Dell host, then to the HPE host.
4. Execute the manual rows that the lab can run: the BMC console evidence for TC-FUNC-02, TC-FUNC-08 against `HostFirmwareComponents`, TC-NFR-PERF-02 if a slow BMC is available, and TC-NFR-COMPAT-03 from the reported Redfish versions.
5. Record the result on [METAL-2015](https://redhat.atlassian.net/browse/METAL-2015).

### 3.2 Environment

- An OpenShift 5.1 bare-metal IPI cluster whose payload contains the feature. These tests are added on `main` and cherry-picked to `release-5.1`. METAL-1784 still targets openshift-5.1.
- A healthy Cluster Baremetal Operator, Bare Metal Operator, Ironic, and machine API.
- Network access from Ironic to the BMC.
- One dedicated unconsumed Dell host and one dedicated unconsumed HPE host for TC-NFR-COMPAT-01 and TC-NFR-COMPAT-02.
- METAL-2015 also allows a virtual BMC for development. The disruptive pass used for compatibility is the real Dell host and the real HPE host.

### 3.3 Responsibilities

| Role | Name | Responsibility |
|---|---|---|
| QE lead | Steeve Goveas | METAL-2015 plan completeness |
| QE | Salwa Naoum | This plan, the system tests, lab execution, and the result on METAL-2015 |
| Feature owner and development lead | Dmitry Tantsur | Acceptance criteria and product failures |
| Product management | Michal Zasepa | Business requirements |

### 3.4 Interfaces

QE depends on the Cluster Baremetal Operator and baremetal-operator build that ships in the payload, and on Ironic performing Redfish inspection when `inspectionMode` is `fast`. A failure inside Ironic, with the BareMetalHost mode and annotation set correctly, is still a failed case until inventory meets section 2.6.

### 3.5 Resources

One bare-metal IPI cluster for Level0, plus the Dell host and the HPE host for the disruptive runs. Each disruptive run waits up to 20 minutes for the initial inspection and up to 20 minutes for re-inspection.

### 3.6 Training

The tester needs to read a BareMetalHost, a `HardwareData` object, and the test log, and to set `FAST_INSPECTION_BMH` to the intended lab host. No separate product training is required.

### 3.7 Schedule

Level0 execution starts on a payload that contains `inspectionMode`. The Dell and HPE runs start when those hosts are enrolled with `inspectionMode: fast` and no `consumerRef`. METAL-2015 remains the ticket for the manual rows.

### 3.8 Risks and contingencies

| Risk | Contingency |
|---|---|
| The initial inspection finishes before polling sees `inspecting` | Use the completed operation's start and end |
| A run takes longer than one minute | Record the duration and the BMC conditions for TC-FUNC-01 |
| A vendor omits optional Redfish fields | Log the fields that arrived; fail only the minimum inventory |
| No unconsumed fast-mode host exists | Skip the disruptive test; do not change a consumed host |
| Disk type or rotational is wrong for an SSD | Record size and the descriptive fields; do not assert type or rotational |
| The lab cannot slow a BMC to 0.5 seconds per response | Leave TC-NFR-PERF-02 manual |

## 4. General

### 4.1 Quality assurance

A case result is accepted when the command output cited in section 2.9 is retained with the build identifier. Dry-run checks use `--dry-run=server`. A pass of the Level0 test does not close the Dell or HPE compatibility cases.

### 4.2 Metrics

- Cases executed, passed, failed, skipped, and not run, out of the METAL-2015 cases in section 2.2.
- For the disruptive test, the initial duration and the re-inspection duration.

### 4.3 Test coverage

Section 2.2 is the METAL-2015 coverage map. The system tests automate admission, the agent-inspection regression read, initial fast inspection, the required inventory, the no-boot hostname and NIC IP evidence, re-inspection, and the Dell and HPE lab runs. The rows marked manual or not run by this suite stay on METAL-2015 until they are added or explicitly deferred there.

### 4.4 Glossary

| Term | Meaning |
|---|---|
| Fast inspection | `spec.inspectionMode: fast`. Ironic reads inventory through Redfish and does not boot the inspection ramdisk |
| Agent inspection | The default mode. The Ironic Python Agent ramdisk boots on the host and fills inventory, including hostname and NIC IPs |
| HardwareData | The inventory object in `openshift-machine-api` with the same name as the BareMetalHost |
| IPI | Installer-provisioned infrastructure |

### 4.5 Document history

| Version | Date | Description |
|---|---|---|
| 1.0 | 2026-09-15 | METAL-2015 test plan, written by Steeve Goveas and reviewed in cluster-baremetal-operator#692. |
| 1.1 | 2026-12-15 | Drafted the system-test details for the automated cases. |
| 1.2 | 2026-12-15 | Restored the METAL-2015 case identifiers and the level-test-plan sections used by METAL-1947. |

## 5. Approvals

| Role | Name | Date | Result |
|---|---|---|---|
| QE lead | Steeve Goveas | | |
| QE | Salwa Naoum | | |
| Development | Dmitry Tantsur | | |
| Product management | Michal Zasepa | | |
