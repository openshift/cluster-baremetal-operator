# Level Test Plan: Fast Out-of-Band Inspection

| | |
|---|---|
| Document identifier | CBO-LTP-METAL-1784 |
| Standard | IEEE 829-2008, Level Test Plan |
| Test level | System test of Bare Metal Operator inspection on OpenShift |
| Version | 1.1 |
| Date | 2026-12-15 |
| Epic | [METAL-1784](https://redhat.atlassian.net/browse/METAL-1784) |
| Parent feature | [OCPSTRAT-3566](https://redhat.atlassian.net/browse/OCPSTRAT-3566) |
| Target release | openshift-5.2 on `main`; feature acceptance remains openshift-5.1 |

## 1. Introduction

### 1.1 Scope

Fast out-of-band inspection adds `spec.inspectionMode: fast` to a `BareMetalHost`. Ironic reads inventory through the host's Redfish BMC without booting the Ironic Python Agent inspection ramdisk. The resulting inventory is stored in the host's status and in a `HardwareData` object with the same name as the host.

This plan validates:

- API acceptance of fast mode for Redfish, iDRAC, and iLO5 drivers and rejection of invalid or contradictory configurations.
- Initial fast inspection on an unconsumed host.
- CPU, memory, network, storage, system-vendor, and optional firmware data returned through vendor-neutral Redfish resources.
- Evidence that the inspection ramdisk did not run: inspection leaves the hostname and every NIC IP empty.
- Re-inspection after deleting `HardwareData` and adding an empty `inspect.metal3.io` annotation.
- Compatibility on a Dell host using `idrac-virtualmedia` or `idrac-redfish`, and an HPE host using `redfish-virtualmedia`, `ilo5-virtualmedia`, or `ilo5-redfish`.
- Continued readability of `HardwareData` produced for an already-provisioned host by the existing agent-inspection path.

The feature is additive. Agent inspection remains the default when `inspectionMode` is unset.

### 1.2 References

- [OCPSTRAT-3566](https://redhat.atlassian.net/browse/OCPSTRAT-3566), feature requirements and acceptance criteria.
- [METAL-1784](https://redhat.atlassian.net/browse/METAL-1784), Metal3 implementation epic.
- [metal3-io/baremetal-operator inspection e2e](https://github.com/metal3-io/baremetal-operator/blob/main/test/e2e/inspection_test.go), including fast inspection, no-ramdisk evidence, and re-inspection.
- [BareMetalHost inspect annotation](https://github.com/metal3-io/baremetal-operator/blob/main/docs/inspectAnnotation.md).
- IEEE Std 829-2008, IEEE Standard for Software and System Test Documentation.

### 1.3 Test overview

The automated coverage is implemented in `tests-extension/openshift/test/e2e/fast_inspection.go` as two tests.

The Level0 test runs on every bare-metal CI job. It uses server-side dry runs and does not change a host. It validates admission for supported, invalid, contradictory, and IPMI configurations, then verifies that an already-provisioned host whose `inspectionMode` is unset or `agent` has `HardwareData`. It skips when the cluster has no Redfish, iDRAC, or iLO5 host.

The disruptive test runs only when the cluster contains an unconsumed BMH with `spec.inspectionMode: fast` and a Redfish, iDRAC, or iLO5 address. Set `FAST_INSPECTION_BMH` to the host name to choose one host when more than one qualifies. It validates the initial inspection and then deletes `HardwareData` and requests re-inspection. Run it once on the qualified Dell hardware and once on the qualified HPE hardware.

The one-minute acceptance target is recorded by the disruptive test but is not an automated failure threshold. The requirement applies only when individual BMC responses are below 0.1 seconds. The lab has no per-request BMC probe and does not inject latency, so the test records the inspection duration for a person to judge. It does not try to measure each Redfish call.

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

### 2.2 Requirements and traceability

| Case | Requirement | Item | Execution | Automated by |
|---|---|---|---|---|
| TC-FAST-001 | A user can request fast inspection on a Redfish, iDRAC, or iLO5 BMH | TI-API | Automated | Level0 |
| TC-FAST-002 | Invalid `inspectionMode` values are rejected | TI-API | Automated | Level0 |
| TC-FAST-003 | `fast` conflicts with legacy `inspect.metal3.io: disabled` | TI-API | Automated | Level0 |
| TC-FAST-004 | IPMI cannot use fast out-of-band inspection | TI-API | Automated | Level0 |
| TC-FAST-005 | HardwareData from a provisioned host inspected with agent mode remains readable | TI-HD | Automated | Level0 |
| TC-FAST-006 | Fast inspection reaches `available` without an error | TI-BMO, TI-BMH | Automated | Disruptive |
| TC-FAST-007 | Inspection duration is measured for the one-minute acceptance target | TI-BMH, TI-IRONIC | Automated measurement; lab evaluation | Disruptive |
| TC-FAST-008 | CPU count, memory, and at least one NIC are collected | TI-HD | Automated | Disruptive |
| TC-FAST-009 | Additional vendor-neutral inventory is recorded when present | TI-HD | Automated observation | Disruptive |
| TC-FAST-010 | Fast inspection does not run the inspection ramdisk | TI-BMH, TI-HD | Automated | Disruptive |
| TC-FAST-011 | Re-inspection uses fast mode and creates a later inspection operation | TI-BMO, TI-BMH, TI-HD | Automated | Disruptive |
| TC-FAST-012 | Fast inspection works on the qualified Dell configuration | TI-DELL | Lab execution | Disruptive |
| TC-FAST-013 | Fast inspection works on the qualified HPE configuration | TI-HPE | Lab execution | Disruptive |

### 2.3 Features to be tested

- `inspectionMode: fast` accepted on an existing Redfish, iDRAC, or iLO5 BMH using a server-side dry-run patch. The Level0 test skips when no such host exists.
- An enum value outside `disabled`, `agent`, and `fast` rejected by the API.
- The contradictory legacy disabled annotation and fast field rejected by admission.
- A dry-run create with an `ipmi://` address and fast mode rejected because IPMI has no out-of-band inspect interface.
- At least one provisioned BMH whose `inspectionMode` is unset or `agent` has a readable `HardwareData` object. A host inspected with `fast` does not satisfy this check.
- Initial fast inspection passes through `inspecting` and reaches `available` with an empty `status.errorMessage`.
- `status.operationHistory.inspect.start` and `end` are populated and produce a recorded duration.
- `HardwareData` has a CPU count greater than zero, memory greater than zero, and at least one NIC.
- CPU architecture and model; NIC name, masked MAC, model, speed and PCI address; disk size, vendor and model; system manufacturer and product; and BIOS vendor, version and date are logged when Redfish supplies them. Serial numbers are not logged.
- Disk `type` and `rotational` are not pass criteria. Some BMC data classifies SSDs as rotational HDDs.
- BMH status and `HardwareData` contain an empty hostname and empty NIC IPs. These values are populated by the inspection ramdisk; remaining empty is the automated evidence that the ramdisk did not run. Host power state is not a pass criterion.
- After `HardwareData` is deleted and an empty `inspect.metal3.io` annotation is added, the host returns to `available`, removes the annotation, retains `inspectionMode: fast`, and records a new inspection start that is not before the prior inspection end. The test passes if re-inspection is already `available` before a poll observes `inspecting`.

### 2.4 Features not to be tested

The following are outside this Go test:

- Cluster topology differences among multi-node, compact, and single-node deployments. Inspection is a host-to-BMC operation.
- Artificial BMC response delays, including the proposed 0.5-second response case.
- A pass/fail comparison with agent-inspection duration.
- BMC disconnects, transient network faults, or deliberate suppression of Redfish fields.
- Redfish version matrices beyond the firmware installed on the Dell and HPE lab hosts.
- BMC credential storage and TLS certificate validation, which are existing BMH behavior.
- New metrics or diagnostic commands.
- Non-Redfish implementations other than the dry-run IPMI rejection.
- IPI installation-flow changes.
- Provisioning a host after fast inspection.
- GPU inventory, pending suitable enterprise GPU hardware.
- CPU socket count, tracked separately by METAL-2041.
- Assertions on disk type or rotational status.
- Required firmware fields. Firmware is logged only when the BMC returns it.

### 2.5 Approach

The Level0 test selects an existing BMH whose address begins with `redfish`, `idrac`, or `ilo5`. `ilo5-virtualmedia` and `ilo5-redfish` use the Redfish inspect interface, so admission accepts fast mode on them. If no such host exists, the Level0 test skips. All admission operations use `--dry-run=server`, so neither its spec nor annotations are stored. The IPMI case uses a generated BMH manifest with the selected host's credentials reference and boot MAC, a documentation-only IP address, and a unique name; the object is never persisted.

For the regression read, the test searches provisioned BMHs whose `inspectionMode` is unset or `agent` until it finds one with a readable, non-null `HardwareData.spec.hardware`. A provisioned host that was inspected with `fast` does not count. The test does not trigger agent re-inspection and does not reboot a provisioned machine.

The disruptive test selects a BMH only when all these conditions are true:

- `spec.inspectionMode` is `fast`;
- `spec.consumerRef` is absent;
- the BMC driver scheme begins with `redfish`, `idrac`, or `ilo5`.

Set `FAST_INSPECTION_BMH` to a host name to run one specific host. When that variable is set, a host that does not qualify fails the test. When it is unset, the test uses the first qualifying host and skips if none exists. Run the Dell host and the HPE host as two invocations. A Dell result counts only with `idrac-virtualmedia` or `idrac-redfish`. An HPE result counts with `redfish-virtualmedia`, `ilo5-virtualmedia`, or `ilo5-redfish`.

The test polls at two-second intervals. If the initial inspection completed before the test began polling, populated inspection start and end times provide the state-machine evidence. Re-inspection is initiated by deleting the `HardwareData` object and applying `inspect.metal3.io` with an empty value, matching the upstream BMO e2e procedure. Re-inspection passes when the host is `available` and the new inspection start is not before the previous inspection end, including when the `inspecting` state was not observed.

No cleanup patch is required after successful re-inspection: BMO removes the annotation and recreates `HardwareData`, while the configured mode remains `fast`. If execution is interrupted after annotation, BMO continues reconciling the request. The dedicated host remains unconsumed.

### 2.6 Item pass/fail criteria

The Level0 case passes when:

- fast mode is accepted on the selected Redfish, iDRAC, or iLO5 host;
- `banana` is rejected;
- fast mode plus `inspect.metal3.io: disabled` is rejected with a contradictory-values error;
- fast mode on an `ipmi://` host is rejected with the unsupported-driver error; and
- at least one provisioned BMH whose `inspectionMode` is unset or `agent` has `HardwareData`.

The Level0 case skips when the cluster has no Redfish, iDRAC, or iLO5 host.

The disruptive case passes when:

- the host reaches `available` after an inspection operation and has an empty error message;
- CPU count and memory are positive and at least one NIC exists;
- hostname and every NIC IP are empty in both BMH status and `HardwareData`;
- the initial duration is recorded without an unconditional 60-second failure;
- re-inspection returns to `available` with a new operation whose start is not before the first operation's end;
- missing a poll of the `inspecting` state does not fail re-inspection when that new operation is already complete;
- the annotation is removed, mode remains `fast`, error remains empty, and the recreated inventory meets the same assertions.

A Dell or HPE compatibility result passes only on the driver scheme listed in section 2.5. Optional missing Redfish data is recorded but does not fail the case. A nonempty hostname or NIC IP fails because it indicates that agent-derived data was populated.

### 2.7 Suspension criteria and resumption requirements

Suspend disruptive execution if the dedicated host is consumed, its BMC is unreachable, the BMH or `HardwareData` CRDs are unavailable, or another operation changes the selected host while inspection is running.

Resume after the host is unconsumed, BMC access is restored, the operator is healthy, and the BMH is either ready to inspect or has completed its initial fast inspection. Do not repurpose a control-plane or provisioned host for this case.

### 2.8 Test deliverables

- This plan.
- `tests-extension/openshift/test/e2e/fast_inspection.go`.
- Level0 CI results.
- One disruptive Dell result and one disruptive HPE result, including driver, server model, available firmware/Redfish versions, initial and repeat durations, and recorded optional inventory.
- Defect reports for feature, plan, or automation failures found during execution.

### 2.9 Test case procedures

#### TC-FAST-001 Supported fast mode

Precondition: at least one existing BMH has a Redfish, iDRAC, or iLO5 address and does not carry the legacy disabled annotation. If none exists, the test skips.

Steps:

1. Server-side dry-run patch `spec.inspectionMode` to `fast`.

Expected result: admission accepts the resulting BMH and no stored object changes.

#### TC-FAST-002 Invalid mode

Input: the host from TC-FAST-001 and a server-side dry-run patch setting `inspectionMode: banana`.

Expected result: the API rejects the value and the stored host does not change.

#### TC-FAST-003 Contradictory disabled annotation

Input: one server-side dry-run patch setting `spec.inspectionMode: fast` and annotation `inspect.metal3.io: disabled`.

Expected result: admission rejects the resulting host with `inspect.metal3.io annotation and inspectionMode field have contradicting values`.

#### TC-FAST-004 Unsupported IPMI driver

Input: a server-side dry-run create of a BMH with `inspectionMode: fast`, an `ipmi://192.0.2.1` address, valid-shaped boot MAC, and an existing credentials reference.

Expected result: admission rejects the object with `BMC driver ipmi does not support fast (out-of-band) inspection`. The object is not stored and the documentation-only address is never contacted.

#### TC-FAST-005 Agent-inspection regression read

Precondition: the installed bare-metal cluster contains an already-provisioned BMH whose `inspectionMode` is unset or `agent`.

Steps:

1. Find a BMH in `provisioned` whose `inspectionMode` is unset or `agent`.
2. Read the `HardwareData` object with the same name.

Expected result: at least one such host has a readable object with non-null `spec.hardware`. A host inspected with `fast` does not satisfy this case. The test does not request re-inspection.

#### TC-FAST-006 through TC-FAST-010 Initial fast inspection

Precondition: a dedicated, unconsumed BMH has `inspectionMode: fast` and a Redfish, iDRAC, or iLO5 address. Set `FAST_INSPECTION_BMH` to that host's name when the cluster has more than one qualifying host.

Steps:

1. Observe `inspecting`, or read a completed inspection operation if it finished before polling began.
2. Wait for `available`.
3. Read `status.errorMessage`, `status.operationHistory.inspect`, BMH hardware status, and `HardwareData`.
4. Record the operation duration and optional inventory fields.
5. Validate CPU count, memory, NIC presence, hostname and NIC IPs.

Expected result: the host is available without an error; start and end are present; the minimum inventory is present; hostname and all NIC IPs are empty. Duration is reported. Exceeding 60 seconds alone does not fail automation because the test does not measure individual BMC response latency.

#### TC-FAST-011 Re-inspection

Input: the available host and completed operation from TC-FAST-006.

Steps:

1. Save the first inspection end time.
2. Delete the host's `HardwareData`.
3. Set `inspect.metal3.io` to an empty value.
4. Wait until the host is `available` and its inspection start is not before the saved end. Observing `inspecting` is not required when that new operation has already finished.
5. Read the BMH and recreated `HardwareData`.

Expected result: the second inspection start is not before the saved end; `inspectionMode` is still `fast`; the annotation is absent; the error is empty; minimum inventory is present; and hostname and all NIC IPs remain empty.

#### TC-FAST-012 and TC-FAST-013 Hardware compatibility

Inputs:

- Dell lab host with `idrac-virtualmedia` or `idrac-redfish`.
- HPE lab host with `redfish-virtualmedia`, `ilo5-virtualmedia`, or `ilo5-redfish`.

Steps: run TC-FAST-006 through TC-FAST-011 once on each host by setting `FAST_INSPECTION_BMH` to that host's name, and retain the test log.

Expected result: both runs pass. The result records the driver, hardware model, available BMC/BIOS/Redfish versions, inspection durations, and all optional inventory returned by each BMC.

## 3. Test management

### 3.1 Environment

- OpenShift bare-metal IPI cluster containing the feature payload. This pull request targets `main`, which carries the 5.2 line. The same tests cover 5.1 after they are cherry-picked to `release-5.1`. [METAL-1784](https://redhat.atlassian.net/browse/METAL-1784) still targets openshift-5.1, so the Jira bot warns that the epic version does not match `main`.
- Healthy Cluster Baremetal Operator, Bare Metal Operator, Ironic and machine API.
- Network access from Ironic to the BMC.
- One dedicated unconsumed Dell host and one dedicated unconsumed HPE host for compatibility execution.

### 3.2 Responsibilities

QE owns this plan, automated implementation, lab execution, evidence and defect reporting. The feature owner reviews acceptance alignment and investigates product failures. Repository reviewers approve the plan and automation through the normal OpenShift review process.

### 3.3 Risks and contingencies

| Risk | Contingency |
|---|---|
| The initial inspection completes before polling observes `inspecting` | Use the completed inspection operation's start and end as evidence |
| BMC response latency makes a run exceed one minute | Record the duration and BMC conditions; evaluate the conditional acceptance criterion separately |
| A vendor omits optional Redfish fields | Log the available subset; fail only required minimum inventory |
| No dedicated fast-mode host exists | Skip the disruptive case; do not alter a consumed host |
| Disk media classification is incorrect | Record size and descriptive fields; do not assert type or rotational status |

### 3.4 Approval and completion

The plan is complete when the Level0 test passes in CI, the disruptive test passes on both qualified vendor configurations, discovered defects are filed and triaged, and the implementation PR has the normal `lgtm`, `approved`, valid Jira and passing-test status required for merge.
