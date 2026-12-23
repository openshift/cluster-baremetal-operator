# Master Test Plan: Feature parity between platform none and platform external

| | |
|---|---|
| Document identifier | CBO-MTP-METAL-2030 |
| Standard | IEEE Std 829-2008, Master Test Plan. Section 3 is the Level Test Plan for system test. |
| Item under test | [METAL-2030](https://redhat.atlassian.net/browse/METAL-2030) |
| Tracking story | [METAL-2078](https://redhat.atlassian.net/browse/METAL-2078) |
| Parent feature | [OCPSTRAT-3127](https://redhat.atlassian.net/browse/OCPSTRAT-3127), phase 1, OpenShift 5.2 |
| Status | Draft |
| Revision | 0.7 |
| Date | 2026-12-23 |

## 1. Introduction

### 1.1 Document identifier

This document is CBO-MTP-METAL-2030, revision 0.7. It plans the testing for METAL-2030. Later revisions are recorded in section 6.2.

### 1.2 Scope

METAL-2030 requires that Metal components which run on a bare-metal cluster installed with `platform: none` also run on a bare-metal cluster installed with `platform: external`, with no cloud-provider manifests. The release is OpenShift 5.2.

This plan covers:

- The cluster-baremetal-operator decision to enable provisioning on `External` the same way it does on `None`.
- The static check that baremetal-operator, Ironic, and cluster-api-provider-metal3 do not apply a second platform gate.
- System tests that install a `platform: external` cluster, create `provisioning-configuration`, and observe metal3 and baremetal-operator.
- Regression of an existing `platform: none` cluster, including upgrade to the 5.2 build without a platform change.
- The documentation and QE-plan acceptance criteria on the epic, by owner.

Phase 2 migration ([OCPSTRAT-4010](https://redhat.atlassian.net/browse/OCPSTRAT-4010)) and phase 3 removal ([OCPSTRAT-4011](https://redhat.atlassian.net/browse/OCPSTRAT-4011)) are outside this plan. So are installer, MCO, CNO, and ingress changes, which the epic assigns to other work under OCPSTRAT-3127.

### 1.3 References

- [METAL-2030](https://redhat.atlassian.net/browse/METAL-2030), epic
- [METAL-2050](https://redhat.atlassian.net/browse/METAL-2050), cluster-baremetal-operator parity
- [METAL-2070](https://redhat.atlassian.net/browse/METAL-2070), lab prow jobs
- [METAL-2078](https://redhat.atlassian.net/browse/METAL-2078), this test plan
- [OSDOCS-24609](https://redhat.atlassian.net/browse/OSDOCS-24609), documentation
- [openshift/cluster-baremetal-operator#706](https://github.com/openshift/cluster-baremetal-operator/pull/706), merged as `900ea1825cd4649b30844ffe3a4aecdbf3679598` (change `fa6437394`)
- [openshift/release#90221](https://github.com/openshift/release/pull/90221), lab UPI and SNO jobs, merged as `fad96e80caa6e33f79d55b0b1fcef4941542d951` on 2026-12-14
- [openshift/release#90673](https://github.com/openshift/release/pull/90673), day-2 scale jobs for `platform: external` and `platform: none`
- IEEE Std 829-2008, IEEE Standard for Software and System Test Documentation
- Knowledge base articles [4207611](https://access.redhat.com/articles/4207611) and [5020331](https://access.redhat.com/solutions/5020331)

### 1.4 System overview and key features

The installer writes `Infrastructure.status.platformStatus.type` from install-config. `platform: external` becomes `External` and records `platform.external.platformName` and the cloud-controller-manager state. `platform: none` becomes `None`. `platform: baremetal` becomes `BareMetal` and also stores API server internal IPs.

Cluster-baremetal-operator reads that type once at startup in `EnabledFeatures`. After PR 706, `BareMetal`, `None`, and `External` enable Managed, Unmanaged, and Disabled provisioning. The operator deploys metal3 and baremetal-operator when that enablement is true and a `provisioning-configuration` Provisioning object exists. The installer creates that object for `platform: baremetal`. On `none` and `external` it comes from an extra manifest or from the lab scale step.

`getServerInternalIPs` returns no API VIPs for `None` and `External`. Ironic then uses the metal3 pod IP. `BareMetal` keeps using API VIPs. `spec.externalIPs` remains the supported way to put a chosen address in both the Ironic URL and the certificate.

`platform.external.platformName` is informational. The value `oci` is the one name that makes the agent installer require an external cloud controller manager. These tests keep the name `lab` and leave `cloudControllerManager` unset, so the installer records the state as `None`.

Baremetal-operator, the Ironic images, and cluster-api-provider-metal3 do not read the Infrastructure platform type. Once cluster-baremetal-operator deploys them, they do not apply a second platform check. No OpenShift hardware-manager repository was found during the component audit, so there is no hardware-manager gate to change.

### 1.5 Test overview

#### 1.5.1 Organization

Testing is split into three levels:

| Level | Purpose | State |
|---|---|---|
| Unit | CBO enablement and Ironic IP selection | Executed on PR 706. Record the result; rerun if that code changes. |
| Static audit | Other Metal components do not gate on platform type | Executed while implementing METAL-2050. Record the result. |
| System | A real cluster accepts a Provisioning object and brings the metal stack up | UPI and SNO installs passed on 2026-12-16. External day-2 metal startup passed, reported 2026-12-22. The `none` regression and the upgrade are still open. |

Assisted Installer, Hive, and Agent-based install jobs named in the epic stay with the teams that own those install methods. This plan does not execute them. Section 3.3 records that limit and the effect on epic exit.

#### 1.5.2 Master test schedule

Dates are milestones, tied to OpenShift 5.2. A calendar GA date is not part of this plan.

| Milestone | Exit |
|---|---|
| Unit and audit | PR 706 merged. Done. |
| Job definition | UPI and SNO jobs on release PR 90221. Merged. |
| System test | TC-SYS-001 and TC-SYS-002 passed on 2026-12-16. TC-SYS-006 passed, reported 2026-12-22. TC-SYS-003, TC-SYS-004, and TC-SYS-005 are still open. |
| Documentation and QE plans | OSDOCS-24609 merged, and QE records the extended Polarion plans. |
| Epic exit | Section 3.5 exit criteria met. |

#### 1.5.3 Integrity level schema

The integrity level is the consequence if the test item fails in the field.

| Level | Consequence | Examples in this plan |
|---|---|---|
| 4 | Bare-metal provisioning does not start on `external`, or an existing `none` cluster loses provisioning or has its platform rewritten on upgrade | Enablement, UPI install, SNO install, external day-2 metal startup, none regression, none upgrade |
| 3 | `external` and `none` disagree on BMC access, ClusterOperator status, or the `baremetal` install path | BMC comparison, deprecation behavior, `BareMetal` regression |
| 2 | A required job, document, or QE plan is missing, while the product behavior is already proven at level 4 | Docs, Polarion, job schedule |
| 1 | Wording drift that does not change enablement | Sample install-config text owned by OSDOCS-24609 |

Epic exit requires every integrity level 4 case to pass. A failed level 4 case cannot be waived unless this exit sentence is changed in the same pull request. A level 3 failure blocks exit unless this document records a waiver in section 6.2. Level 2 items block the epic acceptance criterion they trace to. Level 1 items are fixed with the documentation work.

#### 1.5.4 Resources summary

- A 5.2 nightly payload whose cluster-baremetal-operator commit is `900ea182` or later.
- The bare-metal lab behind cluster profile `equinix-ocp-metal-qe`, aux host `openshift-qe-metal-ci.ocp.eng.rdu2.dc.redhat.com`.
- The release repository jobs in section 3.8.
- Unit tests already in this repository on `main`.

#### 1.5.5 Responsibilities

| Activity | Owner |
|---|---|
| Unit tests, component audit, lab UPI and SNO jobs | Metal, cluster-baremetal-operator. Stories METAL-2050 and METAL-2070. |
| `platform: none` install still completes, and Metal components do not add a second deprecation warning | Metal for the non-blocking behavior. The installer owns the warning text. |
| Assisted, Hive, and Agent install jobs | The team that owns that install method. |
| Product documentation, including KB 4207611 and KB 5020331 | OSDOCS-24609 |
| Polarion plans for `platform: external` bare metal | QE |

#### 1.5.6 Tools, techniques, methods, and metrics

- Unit tests: `go test` for `controllers` and `provisioning`.
- Static audit: search Metal repositories for Infrastructure platform-type checks.
- System tests: OpenShift CI prow jobs, then `oc` against the installed cluster.
- Comparison method: an `external` result passes when it matches the `none` result for the same provisioning mode, on the same payload. `BareMetal` is compared with its own previous behavior, because it still uses API VIPs.
- Metrics: each epic acceptance criterion in section 3.10 has a test case and a recorded result. Exit counts level 4 failures as blocking.

## 2. Details of the master test plan

### 2.1 Test processes and test levels

**Unit.** `EnabledFeatures` and `GetIronicIPs` are tested in process, with a fake Infrastructure object. No cluster is required. These tests are the regression net for the CBO code. They are not evidence that a cluster comes up.

**Static audit.** Read baremetal-operator, the Ironic image repositories, ironic-standalone-operator, and cluster-api-provider-metal3 for a branch on `Infrastructure.status.platformStatus.type`. The pass condition is that those components do not decide activation from that field. Cluster-baremetal-operator remains the activation trigger.

**System.** Install a cluster and read ClusterOperator, pod, and Infrastructure status. When `SCALE_UPI=true`, wait until the lab creates `provisioning-configuration` with `provisioningNetwork: Disabled`. UPI and SNO installs leave `SCALE_UPI` unset and prove only the install. Metal startup is TC-SYS-006. Run one `none` install and one `none` upgrade on a payload that contains the same CBO commit.

A test level starts only when its entry conditions in section 3.6 hold. A product failure is a failed test, not a reason to skip the level.

### 2.2 Test documentation requirements

| Document | Identifier | When |
|---|---|---|
| Master test plan (this file) | CBO-MTP-METAL-2030 | Before system test is treated as complete |
| Level test cases | Section 3.9 of this file | Same document, to keep one source for the epic |
| Test log | Prow job URL plus the `oc` output listed in the case | For each system run |
| Anomaly report | Jira bug under METAL, linked to METAL-2030 | When a case fails for a product reason |
| Level test report | Short comment on METAL-2030 listing case id, build, result | When the system level finishes |

Unit test output stays in the PR 706 CI log. It does not need a separate report unless those tests are changed.

### 2.3 Test administration

- System jobs are changed in `openshift/release`, not in this repository.
- The UPI job is `metal-upi-ovn-ipv4-external-platform-f14`, cron `15 6 1,15 * *` (06:15 UTC on the 1st and the 15th).
- The SNO job is `metal-sno-ipv4-external-platform-f28`, cron `15 6 8 * *` (06:15 UTC on the 8th).
- The two jobs use the same lab and the same clock, on different days, so one run does not take the lab from the other.
- PR 90221 merged on 2026-12-14. TC-SYS-001 and TC-SYS-002 passed on 2026-12-16. A run that dies before the installer does not satisfy a system case.
- Record the release image digest or nightly name in the test log. A later nightly is a different build and needs its own log.

### 2.4 Test reporting

Report each system case as pass, fail, or blocked.

- **Pass.** Every pass condition in the case holds, on a build that meets the entry conditions.
- **Fail.** The cluster installed, and a product condition failed. Open a METAL bug and link it to the case id.
- **Blocked.** The entry conditions were not met, or the job died before install. Name the blocking condition. A blocked case does not count as a pass and does not by itself prove a product defect.

The level test report on METAL-2030 is the single place a reader can see the latest result of every case in section 3.9.

## 3. Level test plan: system test

Unit and audit cases are included here so the traceability matrix has one list. Their level is marked in the case.

### 3.1 Test items

| Item | Identifier | Build |
|---|---|---|
| cluster-baremetal-operator enablement | `controllers/provisioning_enabled.go` | `900ea182` or later |
| Ironic IP selection | `provisioning/utils.go`, `getServerInternalIPs` | same |
| metal3 and baremetal-operator deployments | Created by CBO when the Provisioning object exists | Image versions from the same nightly |
| Lab install patches | `baremetal-lab-ipi-conf-network-vips`, `baremetal-lab-sno-bip`, load-balancer step | release PR 90221 |
| Provisioning object | `provisioning-configuration`, `provisioningNetwork: Disabled`, created by `baremetal-lab-upi-scale` | same |

### 3.2 Features to be tested

| Feature | Cases |
|---|---|
| `External` enables Managed, Unmanaged, and Disabled provisioning, the same as `None` | TC-UNIT-001 |
| `External` selects the pod IP when no API VIP exists, and does not return an error | TC-UNIT-002 |
| `BareMetal` still uses API VIPs | TC-UNIT-003 |
| baremetal-operator, Ironic, and cluster-api-provider-metal3 have no separate platform gate | TC-AUDIT-001 |
| UPI cluster, `platform: external`, no external cloud controller manager, `SCALE_UPI` unset | TC-SYS-001 |
| SNO cluster, `platform: external`, no external cloud controller manager, `SCALE_UPI` unset | TC-SYS-002 |
| External day-2 run creates `provisioning-configuration` and starts metal3 and Ironic | TC-SYS-006 |
| Each BMC path present on both platforms (Redfish, IPMI, virtual media) matches `none` | TC-SYS-003 |
| A `none` install on the same 5.2 payload still enables provisioning | TC-SYS-004 |
| Upgrade of an existing `none` cluster to that payload keeps platform `None` | TC-SYS-005 |
| A `none` bare-metal install is not blocked by Metal components | TC-DEP-001 |
| Bare-metal docs describe `platform: external` | TC-DOC-001 |
| QE Polarion coverage includes `platform: external` bare metal | TC-QE-001 |

### 3.3 Features not to be tested by this effort

| Feature | Reason |
|---|---|
| Automatic migration of existing `none` clusters | [OCPSTRAT-4010](https://redhat.atlassian.net/browse/OCPSTRAT-4010) |
| Removal of `platform: none`, and blocking new `none` installs | [OCPSTRAT-4011](https://redhat.atlassian.net/browse/OCPSTRAT-4011). 5.2 still accepts `none`. |
| Installer, MCO, CNO, ingress, and other non-Metal operators | Separate epics under OCPSTRAT-3127 |
| `platform: external` with `cloudControllerManager: External`, and `platformName: oci` | Those request a user-supplied cloud controller manager. This epic is the no-CCM path. `platformName: lab` is the value under test. |
| `platform: baremetal` behavior changes | IPI bare metal stays on its own path. TC-UNIT-003 guards it. |
| Assisted Installer, Hive, and Agent-based install matrices | Owned by those install methods. UPI and SNO are the Metal-owned proof that CBO starts. Metal3, baremetal-operator, and Ironic startup is TC-SYS-006. The epic acceptance criterion for the other install methods stays open until those owners report their jobs. |
| Image-based install, which still allows only `none` | Follows the agent-install work, outside this effort |
| dev-scripts `make` as an `external` install | That target writes `platform: baremetal` and does not read `AGENT_PLATFORM_TYPE` |

### 3.4 Approach

Unit cases run with the repository unit tests. They already passed on PR 706. Rerun `make unit` when `EnabledFeatures` or `getServerInternalIPs` changes.

The audit is a code search, already done. Repeat it if a Metal repository adds a platform-type check after 2026-12-07.

System cases use the lab workflows:

- UPI uses workflow `baremetal-lab-upi`. The vips step writes `platform.external.platformName: lab` when `AGENT_PLATFORM_TYPE=external`, and leaves `cloudControllerManager` unset. The load balancer treats `external` like `none`.
- SNO uses workflow `baremetal-lab-sno`. `baremetal-lab-sno-bip` writes the same platform patch. An unset `AGENT_PLATFORM_TYPE` still writes `platform: none`.
- Both workflows include `baremetal-lab-upi-scale` through the `baremetal-lab-upi-install` chain. The step creates `provisioning-configuration` with `provisioningNetwork: Disabled` and waits for Ironic and metal3 only when `SCALE_UPI=true`. The step default is `false`. The script then prints that the cluster does not need a day-2 worker and exits without creating the CR. `metal-upi-ovn-ipv4-external-platform-f14` and `metal-sno-ipv4-external-platform-f28` do not set `SCALE_UPI`.
- The runs that create the CR are `metal-upi-ovn-ipv4-external-platform-day2-scale-f14` and `metal-upi-ovn-ipv4-day2-scale-f14`. Both set `SCALE_UPI=true`. The external job is TC-SYS-006. The `none` job is TC-SYS-004.

The `none` regression that must show metal3 running is `metal-upi-ovn-ipv4-day2-scale-f14`, which keeps the workflow's default `platform: none`. The upgrade case is `metal-upi-ovn-ipv4-none-upgrade-f14` on release PR 90786. It installs 4.22 with `SCALE_UPI=true`, then upgrades to the 5.2 nightly. TC-SYS-005 stays open until a run is logged. TC-SYS-006 passed on `metal-upi-ovn-ipv4-external-platform-day2-scale-f14`, reported 2026-12-22.

After install, collect:

```bash
oc get infrastructure cluster -o jsonpath='type={.status.platformStatus.type}{"\n"}platform={.status.platform}{"\n"}name={.spec.platformSpec.external.platformName}{"\n"}ccm={.status.platformStatus.external.cloudControllerManager.state}{"\n"}'
oc get clusteroperator baremetal -o yaml
oc get provisioning provisioning-configuration -o yaml
oc get pods -n openshift-machine-api
```

The installer stores `platformName` on `spec.platformSpec.external`. `status.platformStatus.external` carries the cloud controller manager state only.

Confirm the CBO commit in the payload before judging a failure:

```bash
oc adm release info <release-image> --commits | grep cluster-baremetal-operator
```

The commit must be `900ea182` or a descendant. An older payload cannot pass or fail the system cases.

### 3.5 Item pass/fail criteria

These are the conditions `baremetal-lab-upi-platform-check` enforces.

An `external` install with `SCALE_UPI` unset passes when all of the following hold:

- `Infrastructure.status.platform` and `status.platformStatus.type` are `External`.
- `spec.platformSpec.external.platformName` is `lab`.
- `status.platformStatus.external.cloudControllerManager.state` is `None`.
- ClusterOperator `baremetal` is `Available=True` with reason `WaitingForProvisioningCR`, `Progressing=False`, `Degraded=False`, and `Disabled=False`.
- `provisioning-configuration` is absent. Metal pods are not required. `Available=True` with `Degraded=True` or `Progressing=True` fails.

A `SCALE_UPI=true` run passes when the platform conditions for that platform hold, and:

- `provisioning-configuration` exists and `spec.provisioningNetwork` is `Disabled`.
- ClusterOperator `baremetal` is `Available=True` with reason `DeployComplete`, `Progressing=False`, `Degraded=False`, and `Disabled=False`.
- At least three pods named `metal3*` are `Running`, and at least three named `ironic*` are `Running`, in `openshift-machine-api`.
- Each day-2 BareMetalHost whose name matches `*-a-*` has `provisioning.state` `provisioned`, and its node is `Ready=True`.

A `none` install passes when the type stays `None`, the ClusterOperator conditions for that job's `SCALE_UPI` value hold, and no Metal component stops the install.

An upgrade passes when the type is still `None` after the upgrade and the `SCALE_UPI=true` conditions still hold.

BMC (TC-SYS-003) is compared per access path: Redfish, IPMI, and virtual media. A path passes when the `external` job and the `none` job both have a host on that path and the hosts reach the same provisioned or manageable state. A path that lacks a host on either job is not exercised. An unexercised path is not a pass. A host that exists on only one platform is not a pass.

A case fails when the cluster is up and any exercised condition above is false.

### 3.6 Suspension criteria and resumption requirements

Suspend the affected cases, and mark them blocked, when:

- The nightly does not contain cluster-baremetal-operator `900ea182` or a descendant.
- The 5.2 CI tags `tests-private:5.2`, `tests-private-ui:5.2`, or `cluster-api-actuator-pkg-test:5.2` are missing, so the prow job cannot import its test images. Waiting on a payload nightly does not create those tags. They appear only after the image promotion config publishes them.
- The job fails while importing `ci-datarouter2reportportal-latest` or another input image before the installer starts.
- The lab aux host is unreachable.
- The install produced a platform other than the one the case required. Stop. Do not debug metal3 on that cluster for this plan. Fix the install patch and rerun.

Resume by rerunning the blocked case from the start on a build that clears the condition. Passed unit cases stay passed until the code they cover changes. Do not reuse a log from a payload that lacks `900ea182`.

### 3.7 Test deliverables

- This plan.
- PR 706 CI log for the unit cases.
- The audit note in TC-AUDIT-001.
- One prow log and the `oc` output from section 3.4 for each system case.
- Bugs filed from failed cases.
- The level test report comment on METAL-2030.
- OSDOCS-24609 and the QE Polarion update, as the level 2 deliverables.

### 3.8 Environmental needs

| Need | Value |
|---|---|
| Release | OpenShift 5.2 nightly, imagestream `ocp/5.2` |
| CBO source | `main` at or after `900ea182` |
| UPI job | `periodic-ci-openshift-openshift-tests-private-release-5.2-amd64-nightly-metal-upi-ovn-ipv4-external-platform-f14` |
| UPI workflow | `baremetal-lab-upi`, 3 masters, 2 workers, `AGENT_PLATFORM_TYPE=external`, `AGENT_PLATFORM_NAME=lab` |
| SNO job | `periodic-ci-openshift-openshift-tests-private-release-5.2-amd64-nightly-metal-sno-ipv4-external-platform-f28` |
| External day-2 job | `periodic-ci-openshift-openshift-tests-private-release-5.2-amd64-nightly-metal-upi-ovn-ipv4-external-platform-day2-scale-f14`, `SCALE_UPI=true`, release PR 90673 |
| SNO workflow | `baremetal-lab-sno`, 1 master, 0 workers, `RESERVE_BOOTSTRAP=false`, same platform env |
| Cluster profile | `equinix-ocp-metal-qe` |
| Aux host | `openshift-qe-metal-ci.ocp.eng.rdu2.dc.redhat.com` |
| Namespace | `openshift-machine-api` |

The SNO workflow includes the UPI scale step. That step adds a worker only when `SCALE_UPI=true`. The external SNO job does not set it, so a worker-add failure on that job is a test-procedure issue, not evidence about `platform: external`.

### 3.9 Test cases

#### TC-UNIT-001 — External enablement matches None

| | |
|---|---|
| Level | Unit |
| Integrity | 4 |
| Requirement | METAL-2050, METAL-2030 component enablement |
| Procedure | Run `TestIsEnabled` subtest `ExternalPlatform` and `TestExternalPlatformMatchesNoneProvisioningNetworks` in `controllers/provisioning_enabled_test.go`. |
| Pass | `External` is enabled. Managed, Unmanaged, and Disabled provisioning match `None`. |
| Result | Pass on PR 706, merge `900ea182`. |

#### TC-UNIT-002 — External Ironic IP falls back to the pod IP

| | |
|---|---|
| Level | Unit |
| Integrity | 4 |
| Requirement | METAL-2050 |
| Procedure | Run `TestGetIronicIPs` subtest `External with no API VIPs falls back to pod IPs` in `provisioning/utils_test.go`. |
| Pass | The call returns `192.168.111.22` and no error. The provisioning network in that case is Disabled. |
| Result | Pass on PR 706, merge `900ea182`. |

#### TC-UNIT-003 — BareMetal VIP path stays in place

| | |
|---|---|
| Level | Unit |
| Integrity | 3 |
| Requirement | `platform: baremetal` unchanged, and existing `none` cases kept |
| Procedure | Run the `NonePlatform` and BareMetal subtests in `TestIsEnabled` and `TestGetIronicIPs`, including `BareMetal with populated apiServerInternalIPs uses those IPs`. |
| Pass | `None` stays enabled. A BareMetal Infrastructure with API VIPs returns those VIPs. |
| Result | Pass on PR 706, merge `900ea182`. |

#### TC-AUDIT-001 — No second platform gate

| | |
|---|---|
| Level | Static audit |
| Integrity | 3 |
| Requirement | METAL-2030 component list: baremetal-operator, metal3, Ironic, hardware-manager |
| Procedure | Search those components for a branch on Infrastructure platform type that treats `None` as enabled and `External` as disabled. |
| Pass | baremetal-operator, Ironic, ironic-image, ironic-standalone-operator, and cluster-api-provider-metal3 do not make that decision. No OpenShift hardware-manager repository was found to change. Activation remains the CBO deploy. |
| Result | Pass as of the METAL-2050 audit. Repeat if those repositories gain a platform check. |

#### TC-SYS-001 — UPI external cluster

| | |
|---|---|
| Level | System |
| Integrity | 4 |
| Requirement | METAL-2070, epic CI parity for UPI |
| Entry | Section 3.6 clear. Job `metal-upi-ovn-ipv4-external-platform-f14` from PR 90221. |
| Procedure | Run the job. After install, collect the commands in section 3.4. |
| Pass | Section 3.5 conditions for an `external` install with `SCALE_UPI` unset. Metal startup is TC-SYS-006. |
| Result | Pass for the install with `SCALE_UPI` unset. Reported 2026-12-16. The job does not create `provisioning-configuration`. |

#### TC-SYS-002 — SNO external cluster

| | |
|---|---|
| Level | System |
| Integrity | 4 |
| Requirement | METAL-2070 |
| Entry | Section 3.6 clear. Job `metal-sno-ipv4-external-platform-f28`. |
| Procedure | Run the job. Confirm `sno_bip_patch_install_config.yaml` contributed `platform: external` with `platformName: lab`. Collect the commands in section 3.4. |
| Pass | Section 3.5 conditions for an `external` install with `SCALE_UPI` unset. Metal startup is TC-SYS-006. |
| Result | Pass for the install with `SCALE_UPI` unset. Reported 2026-12-16. The job does not create `provisioning-configuration`. |

#### TC-SYS-006 — External day-2 provisioning starts

| | |
|---|---|
| Level | System |
| Integrity | 4 |
| Requirement | METAL-2070. Metal3 and Ironic start on `platform: external` once `provisioning-configuration` exists. |
| Entry | Section 3.6 clear. Job `metal-upi-ovn-ipv4-external-platform-day2-scale-f14` from release PR 90673. |
| Procedure | Run the job. It sets `AGENT_PLATFORM_TYPE=external`, `AGENT_PLATFORM_NAME=lab`, and `SCALE_UPI=true`. Collect the commands in section 3.4. |
| Pass | Section 3.5 `external` platform conditions and the `SCALE_UPI=true` conditions: `provisioning-configuration` with `provisioningNetwork: Disabled`, ClusterOperator reason `DeployComplete`, and metal3 and Ironic `Running`. |
| Result | Pass. Reported 2026-12-22. The job is `metal-upi-ovn-ipv4-external-platform-day2-scale-f14`. TC-SYS-001 does not satisfy this case, and a pass of the platform `none` job does not either. |

#### TC-SYS-003 — BMC parity with none

| | |
|---|---|
| Level | System |
| Integrity | 3 |
| Requirement | Epic requirement that BMC access works as it does on `none`. Redfish, IPMI, and virtual media are recorded separately. |
| Entry | TC-SYS-006 has a host, and `metal-upi-ovn-ipv4-day2-scale-f14` has a host on the same access path. This case does not replace TC-SYS-006. |
| Procedure | For Redfish, IPMI, and virtual media, compare a host on the external day-2 job with a host on the none day-2 job that uses that path, on the same lab and payload. The day-2 jobs create a Redfish BareMetalHost. Leave a path with no host on either job not exercised. |
| Pass | Section 3.5 BMC rule. Record which paths were not exercised. Those paths are not a pass. |
| Result | Not run. |

#### TC-SYS-004 — None install on the same payload

| | |
|---|---|
| Level | System |
| Integrity | 4 |
| Requirement | Epic: no regression for clusters still using `platform: none` |
| Procedure | Run `metal-upi-ovn-ipv4-day2-scale-f14` on the same nightly as TC-SYS-001. It leaves `AGENT_PLATFORM_TYPE` unset, so the workflow writes `platform: none`, and it sets `SCALE_UPI=true`. Collect the commands in section 3.4. |
| Pass | Type is `None`. The `SCALE_UPI=true` conditions in section 3.5 hold. |
| Result | Not run for this plan. |

#### TC-SYS-005 — None upgrade keeps the platform

| | |
|---|---|
| Level | System |
| Integrity | 4 |
| Requirement | Epic: existing `none` bare-metal clusters upgrade to 5.2 |
| Procedure | Run `metal-upi-ovn-ipv4-none-upgrade-f14`. It installs 4.22 with `SCALE_UPI=true`, upgrades to the amd64 5.2 nightly, and does not edit the Infrastructure object. Collect the commands in section 3.4 after the upgrade. |
| Pass | Type remains `None`. The `SCALE_UPI=true` conditions in section 3.5 hold. |
| Result | Not run. The job is on release PR 90786. |

#### TC-DEP-001 — None install is not blocked

| | |
|---|---|
| Level | System |
| Integrity | 3 |
| Requirement | Epic deprecation handling for 5.2 |
| Procedure | During TC-SYS-004, confirm the install reaches a ready cluster. Record whether the installer deprecation warning is present in the install log. Metal components must not be the source of a second warning and must not stop the install. |
| Pass | The `none` install completes. Any warning that is present comes from the installer. |
| Result | Not run. |

#### TC-DOC-001 — Bare-metal docs

| | |
|---|---|
| Level | Acceptance |
| Integrity | 2 |
| Requirement | Epic documentation, OSDOCS-24609 |
| Procedure | Confirm the doc update and KB 4207611 and KB 5020331 describe bare metal on `platform: external`, and that sample install-config for this path uses `external` with no cloud-provider manifests. |
| Pass | OSDOCS-24609 is merged and those articles match the 5.2 behavior in section 1.4. |
| Result | OSDOCS-24609 is New. |

#### TC-QE-001 — Polarion plans

| | |
|---|---|
| Level | Acceptance |
| Integrity | 2 |
| Requirement | Epic: QE test plans extended for `platform: external` bare metal |
| Procedure | QE duplicates or extends the Polarion plans that currently install bare metal with `platform: none`, using the pass conditions in section 3.5. |
| Pass | QE records the plan ids on METAL-2030. |
| Result | Not started in this document. |

### 3.10 Traceability

| Epic acceptance criterion | Cases | Exit note |
|---|---|---|
| Metal components are enabled and functional on `platform: external` | TC-UNIT-001, TC-UNIT-002, TC-AUDIT-001, TC-SYS-001, TC-SYS-002, TC-SYS-006, TC-SYS-003 | UPI and SNO installs passed. TC-SYS-006 passed, reported 2026-12-22. BMC comparison is still open. |
| CI jobs for bare metal with `platform: external` are passing | TC-SYS-001, TC-SYS-002, TC-SYS-006 | UPI, SNO, and the external day-2 job passed. Assisted, Hive, and Agent jobs are outside this effort. See section 3.3. |
| QE test plans are extended | TC-QE-001 | Owned by QE. |
| No regression for `platform: none` | TC-SYS-004, TC-DEP-001, TC-UNIT-003 | Open at system level. |
| Existing `none` clusters upgrade to 5.2 | TC-SYS-005 | Open. The job is on release PR 90786 and has no logged pass. |
| Documentation updates are merged | TC-DOC-001 | Open. |

## 4. Risks and contingencies

| Risk | Integrity | Contingency |
|---|---|---|
| The 5.2 private test images are not published (`tests-private`, `tests-private-ui`, `cluster-api-actuator-pkg-test`). The job fails at import. | 2, blocks level 4 execution | The 2026-12-16 UPI and SNO runs completed, so this did not block those two cases. A later run that dies at import is blocked, not a product failure. Retargeting the job to 5.1 is a different build and does not pass this plan. |
| The reportportal input image is missing from the pipeline ImageStream. The job ends in about two minutes, after the release import and before install. | 2 | Rerun. Do not file a platform defect from that log. |
| A later SNO job sets `SCALE_UPI=true`. The scale step then tries to add a worker, and the external SNO job sets workers to 0. | 3 | The current TC-SYS-002 job does not set `SCALE_UPI`, so the step skips. If a future run enables it and fails in the worker add, fix or bound the step, then rerun. Do not count that as an `External` enablement failure. |
| A rehearsal uses a nightly older than `900ea182`. | 4 | Discard the log. Section 3.6. |
| `platformName: oci` or an explicit external cloud controller manager is copied into the lab patch. | 4 | The patch in PR 90221 sets `lab` and leaves the CCM unset. Reject a change that sets `oci`. |
| Readers treat the unit tests, or the UPI and SNO passes, as full epic exit. | 4 | TC-SYS-001 and TC-SYS-002 passed without starting metal3. TC-SYS-006 passed, reported 2026-12-22. TC-SYS-004, TC-SYS-005, TC-DOC-001, and TC-QE-001 are still open. METAL-2050 being Closed does not close the epic. |
| The epic's Assisted, Hive, and Agent scenarios have no Metal job. | 2 | UPI and SNO prove the install path with `SCALE_UPI` unset. Metal startup is TC-SYS-006. Epic exit still needs those owners to report their jobs, or an explicit waiver on METAL-2030. |

## 5. Approvals

Approval means the approver accepts this plan as the test basis for METAL-2030. It does not record test results.

| Role | Name | Date | Result |
|---|---|---|---|
| Metal feature owner | | | |
| QE | | | |
| Docs (OSDOCS-24609) | | | |

## 6. General

### 6.1 Glossary

| Term | Meaning |
|---|---|
| CBO | cluster-baremetal-operator. Decides whether provisioning is enabled and deploys metal3 and baremetal-operator. |
| BMO | baremetal-operator. Manages BareMetalHost objects after CBO deploys it. |
| Provisioning object | `metal3.io/v1alpha1` Provisioning named `provisioning-configuration`. |
| CCM | Cloud controller manager. Unset in install-config is recorded as `None`. |
| platformName | Informational field on `platform.external`. `lab` in these tests. `oci` is out of scope. |
| Integrity level | Field impact if the case fails. Defined in section 1.5.3. |
| Blocked | The case did not run under valid entry conditions. |

### 6.2 Document change procedures and history

File a change to this plan as a pull request against `docs/test-plans/METAL-2030-test-plan.md`. A change that drops a level 4 case, or that waives a failed level 3 case, needs the Metal feature owner to approve the pull request and needs a row in the history below. A failed level 4 case cannot be waived. Accepting a level 4 failure requires the same pull request to change the exit sentence in section 1.5.3, with the Metal feature owner's approval and a history row. Editorial fixes do not.

| Revision | Date | Description |
|---|---|---|
| 0.1 | 2026-12-16 | Initial draft for METAL-2030. |
| 0.2 | 2026-12-16 | Record TC-SYS-001 and TC-SYS-002 as pass. Link [METAL-2078](https://redhat.atlassian.net/browse/METAL-2078). |
| 0.3 | 2026-12-21 | The scale step creates the Provisioning CR only when `SCALE_UPI=true`. Pass conditions match `baremetal-lab-upi-platform-check`, including `Progressing=False` and `Degraded=False`. A BMC path passes only when both platforms have a comparable host. |
| 0.4 | 2026-12-21 | Add TC-SYS-006, a level 4 case for `metal-upi-ovn-ipv4-external-platform-day2-scale-f14`. UPI and SNO installs stay recorded separately and do not prove metal startup. |
| 0.5 | 2026-12-22 | Record TC-SYS-006 as pass. The job is `metal-upi-ovn-ipv4-external-platform-day2-scale-f14`. |
| 0.6 | 2026-12-23 | A failed level 4 case cannot be waived unless section 1.5.3 is changed in the same pull request. |
| 0.7 | 2026-12-23 | UPI and SNO installs with `SCALE_UPI` unset prove the install only. Metal3, baremetal-operator, and Ironic startup is TC-SYS-006. |
