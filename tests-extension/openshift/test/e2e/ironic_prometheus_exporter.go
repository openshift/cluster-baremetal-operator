package baremetal

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	g "github.com/onsi/ginkgo/v2"
	o "github.com/onsi/gomega"
	compat_otp "github.com/openshift/origin/test/extended/util/compat_otp"
	"k8s.io/apimachinery/pkg/util/wait"
	e2e "k8s.io/kubernetes/test/e2e/framework"
)

var _ = g.Describe("[OTP][sig-baremetal][Level0] IPI BareMetal", func() {
	defer g.GinkgoRecover()
	var (
		oc = compat_otp.NewCLI("ironic-prometheus-exporter", compat_otp.KubeConfigPath())
	)
	g.BeforeEach(func() {
		SkipIfNotBaremetalCluster(oc)
	})

	// author: jhajyahy@redhat.com
	// Covers TC-IPE-040 (enable/disable), TC-IPE-041 (ServiceMonitor,
	// PrometheusRule and port created and removed) and TC-IPE-046 (Day-2
	// enablement does not disrupt BMHs).
	g.It("Author:jhajyahy-Medium-88191-Verify Ironic Prometheus Exporter can be enabled and metrics are exposed [Serial]", func() {
		g.By("Save current provisioning-configuration")
		_, err := oc.AsAdmin().Run("get").Args("provisioning", "provisioning-configuration", "-o=yaml").OutputToFile("prov-backup.yaml")
		o.Expect(err).NotTo(o.HaveOccurred())

		originalExporterState := getPrometheusExporterEnabled(oc)
		e2e.Logf("Original prometheusExporter enabled state: %s", originalExporterState)

		defer func() {
			g.By("Restore original provisioning configuration")
			restorePrometheusExporter(oc, originalExporterState)
			if originalExporterState == "true" {
				waitForIPEMonitoringResources(oc, true)
			}

			cboStatus, err := checkOperator(oc, "baremetal")
			o.Expect(err).NotTo(o.HaveOccurred())
			o.Expect(cboStatus).To(o.BeTrue())
		}()

		if originalExporterState == "true" {
			// On a cluster installed with the exporter on, enabling it changes
			// nothing and no rollout happens, so turn it off first.
			g.By("Exporter is already enabled; disable it first so the enable path can be tested")
			podBeforeDisable := getMetal3StatePod(oc)
			patchPrometheusExporter(oc, false)
			waitForMetal3PodRecreated(oc, podBeforeDisable, "disabling IPE before the enable test")
			waitForIPEMonitoringResources(oc, false)
		}

		g.By("Get current metal3 pod name before enabling IPE")
		oldMetal3Pod := getMetal3StatePod(oc)
		e2e.Logf("Current metal3 pod before enabling IPE: %s", oldMetal3Pod)

		g.By("Record BareMetalHost state before Day-2 enablement")
		bmhsBefore := bmhSnapshot(oc)
		e2e.Logf("Recorded state of %d BareMetalHosts before enabling IPE", len(bmhsBefore))

		g.By("Enable Ironic Prometheus Exporter via provisioning configuration patch")
		patchPrometheusExporter(oc, true)

		g.By("Verify prometheusExporter is enabled in provisioning configuration")
		o.Expect(getPrometheusExporterEnabled(oc)).Should(o.Equal("true"))

		g.By("Wait for metal3 pod to be recreated after enabling IPE")
		metal3Pod := waitForMetal3PodRecreated(oc, oldMetal3Pod, "enabling IPE")
		e2e.Logf("Metal3 pod recreated: %s", metal3Pod)

		g.By("Verify metal3 pod gained the ironic-prometheus-exporter container")
		o.Expect(metal3PodContainerNames(oc, metal3Pod)).To(o.ContainElement(ipeContainerName), "expected container %s in pod %s after enabling IPE", ipeContainerName, metal3Pod)

		g.By("Verify ServiceMonitor, PrometheusRule and metal3-state metrics port 9608 are created")
		waitForIPEMonitoringResources(oc, true)

		g.By("Verify Ironic Prometheus Exporter metrics endpoint is accessible")
		// IPE serves an empty page until Ironic's first sensor cycle, which
		// starts about one collection interval after Ironic does.
		interval := getPrometheusExporterField(oc, "sensorCollectionInterval")
		if interval == "" {
			interval = ipeDefaultSensorInterval
		}
		intervalSeconds, err := strconv.Atoi(interval)
		o.Expect(err).NotTo(o.HaveOccurred(), "sensorCollectionInterval %q is not a number", interval)
		err = wait.PollUntilContextTimeout(context.Background(), 5*time.Second, time.Duration(intervalSeconds)*time.Second+2*time.Minute, true, func(context.Context) (bool, error) {
			metricsCmd := "curl -s --max-time 30 http://metal3-state.openshift-machine-api.svc:9608/metrics"
			cmd := []string{"-n", machineAPINamespace, metal3Pod, "-c", "metal3-ironic", "--", "/bin/sh", "-c", metricsCmd}
			metrics, err := ocStdout(oc.AsAdmin().WithoutNamespace().Run("exec").Args(cmd...))
			if err != nil {
				e2e.Logf("Failed to curl metrics endpoint: %v", err)
				return false, nil
			}

			if metrics == "" {
				e2e.Logf("Metrics endpoint returned empty response, retrying...")
				return false, nil
			}

			if !strings.Contains(metrics, "# HELP") && !strings.Contains(metrics, "# TYPE") {
				e2e.Logf("Metrics endpoint did not return Prometheus format, retrying...")
				return false, nil
			}

			e2e.Logf("Ironic Prometheus Exporter metrics endpoint is accessible and returning data")
			return true, nil
		})
		compat_otp.AssertWaitPollNoErr(err, "Failed to access metrics endpoint or metrics not available")

		if len(bmhsBefore) == 0 {
			e2e.Logf("TC-IPE-046 not checked: no BareMetalHost was in a steady state with operationalStatus OK before enabling IPE")
		} else {
			g.By("Verify Day-2 enablement did not change BareMetalHost state or trigger re-inspection")
			waitForBMHsUnchanged(oc, bmhsBefore, bmhSettleHold, 15*time.Minute)
		}

		g.By("Verify cluster baremetal operator is still available after enabling exporter")
		cboStatus, err := checkOperator(oc, "baremetal")
		o.Expect(err).NotTo(o.HaveOccurred())
		o.Expect(cboStatus).To(o.BeTrue())

		g.By("Test disabling Ironic Prometheus Exporter")
		oldMetal3PodBeforeDisable := metal3Pod
		e2e.Logf("Current metal3 pod before disabling IPE: %s", oldMetal3PodBeforeDisable)

		patchPrometheusExporter(oc, false)

		g.By("Verify prometheusExporter is disabled in provisioning configuration")
		o.Expect(getPrometheusExporterEnabled(oc)).Should(o.Equal("false"))

		g.By("Wait for metal3 pod to be recreated after disabling IPE")
		newMetal3PodAfterDisable := waitForMetal3PodRecreated(oc, oldMetal3PodBeforeDisable, "disabling IPE")

		g.By("Verify metal3 pod no longer has the ironic-prometheus-exporter container")
		o.Expect(metal3PodContainerNames(oc, newMetal3PodAfterDisable)).NotTo(o.ContainElement(ipeContainerName), "expected container %s removed from pod %s after disabling IPE", ipeContainerName, newMetal3PodAfterDisable)

		g.By("Verify ServiceMonitor, PrometheusRule and metal3-state metrics port are removed")
		waitForIPEMonitoringResources(oc, false)

		g.By("Verify metrics endpoint is no longer accessible after disabling")
		err = wait.PollUntilContextTimeout(context.Background(), 5*time.Second, 60*time.Second, true, func(context.Context) (bool, error) {
			metricsCmd := "curl -s --max-time 10 -o /dev/null -w '%{http_code}' http://metal3-state.openshift-machine-api.svc:9608/metrics"
			cmd := []string{"-n", machineAPINamespace, newMetal3PodAfterDisable, "-c", "metal3-ironic", "--", "/bin/sh", "-c", metricsCmd}
			// curl prints 000 when it cannot connect, and exits non-zero, so
			// oc exec also returns an error then. Only 000 on stdout means
			// the endpoint is gone; an oc exec failure without it, or any
			// HTTP status, means try again.
			httpCode, _, execErr := oc.AsAdmin().WithoutNamespace().Run("exec").Args(cmd...).Outputs()
			httpCode = strings.TrimSpace(httpCode)
			if httpCode == "000" {
				e2e.Logf("Metrics endpoint is no longer accessible (curl could not connect) - expected")
				return true, nil
			}

			e2e.Logf("Metrics endpoint still answers or could not be checked (HTTP code %q, error: %v), retrying...", httpCode, execErr)
			return false, nil
		})
		compat_otp.AssertWaitPollNoErr(err, "Metrics endpoint is still accessible after disabling IPE - expected it to become inaccessible")
		e2e.Logf("Metrics endpoint is no longer accessible after disabling IPE (expected)")

		g.By("Verify cluster baremetal operator is still available after disabling exporter")
		cboStatus, err = checkOperator(oc, "baremetal")
		o.Expect(err).NotTo(o.HaveOccurred())
		o.Expect(cboStatus).To(o.BeTrue())
	})

	// author: jhajyahy@redhat.com
	// Specs that need the exporter enabled and the default rules deployed.
	// OTE runs each spec on its own, so BeforeAll and AfterAll run once per
	// spec there: each spec must stand alone, and spec order is not
	// guaranteed. Setup enables the exporter and turns default rules on if
	// needed, and teardown restores both; on a cluster that already has
	// them, setup and teardown change nothing.
	g.Context("IPE cluster monitoring integration [Serial]", g.Serial, g.Ordered, func() {
		var originalExporterState string
		var rulesOriginallyDisabled bool
		// Ginkgo runs AfterAll even when BeforeAll skips or fails. Without
		// a recorded state, AfterAll must not touch the cluster: an empty
		// state would read as "was disabled" and turn IPE off.
		var recordedOriginal bool

		g.BeforeAll(func() {
			SkipIfNotBaremetalCluster(oc)

			originalExporterState = getPrometheusExporterEnabled(oc)
			rulesOriginallyDisabled = defaultRulesDisabled(oc)
			recordedOriginal = true
			e2e.Logf("Original prometheusExporter enabled state: %q, disableDefaultPrometheusRules: %v", originalExporterState, rulesOriginallyDisabled)

			if rulesOriginallyDisabled {
				// Toggling this does not restart metal3 (see 91037). Without
				// it, 90683 and 91038 would have nothing to check.
				g.By("Enable default PrometheusRules for the test")
				_, err := patchPrometheusExporterField(oc, "disableDefaultPrometheusRules", "false")
				o.Expect(err).NotTo(o.HaveOccurred(), "failed to patch disableDefaultPrometheusRules=false")
			}

			if originalExporterState != "true" {
				oldMetal3Pod := getMetal3StatePod(oc)
				g.By("Enable Ironic Prometheus Exporter")
				patchPrometheusExporter(oc, true)
				o.Expect(getPrometheusExporterEnabled(oc)).Should(o.Equal("true"))
				waitForMetal3PodRecreated(oc, oldMetal3Pod, "enabling IPE")
			}

			waitForIPEMonitoringResources(oc, true)
		})

		g.AfterAll(func() {
			if !recordedOriginal {
				e2e.Logf("Original prometheusExporter state was not recorded; leaving the cluster as it is")
				return
			}
			// Only undo what BeforeAll changed, using the values recorded
			// there: a spec such as 91037 restores the setting it saw, which
			// is the one BeforeAll forced.
			if rulesOriginallyDisabled {
				g.By("Restore disableDefaultPrometheusRules=true")
				_, err := patchPrometheusExporterField(oc, "disableDefaultPrometheusRules", "true")
				o.Expect(err).NotTo(o.HaveOccurred(), "failed to restore disableDefaultPrometheusRules=true")
				if originalExporterState == "true" {
					waitForIPEPrometheusRuleState(oc, false)
				}
			}
			if originalExporterState != "true" {
				g.By("Restore original prometheusExporter state (disabled)")
				restorePrometheusExporter(oc, originalExporterState)
				waitForIPEMonitoringResources(oc, false)
			}

			cboStatus, err := checkOperator(oc, "baremetal")
			o.Expect(err).NotTo(o.HaveOccurred(), "failed to check baremetal ClusterOperator after restore")
			o.Expect(cboStatus).To(o.BeTrue(), "expected baremetal ClusterOperator available after restore")
		})

		g.It("Author:jhajyahy-Medium-90683-Verify default Baremetal PrometheusRule groups are loaded [Serial]", func() {
			if defaultRulesDisabled(oc) {
				g.Skip("disableDefaultPrometheusRules is true, so the default rules are not deployed")
			}
			g.By("Verify platform Prometheus loaded baremetal.health and baremetal.monitoring from metal3-defaults, including BaremetalStaleMetrics (> 300 s for 5m)")
			waitForMetal3DefaultAlertRules(oc)
		})

		g.It("Author:jhajyahy-Medium-90726-Verify Ironic collects BMC sensor data and IPE exports hardware metrics [Serial]", func() {
			redfishHosts := deployedRedfishBareMetalHosts(oc)
			if len(redfishHosts) == 0 {
				g.Skip("No deployed BareMetalHost with a Redfish/iDRAC BMC address; Ironic only collects sensor data for active nodes and IPE only parses Redfish sensors")
			}

			metal3Pod := getMetal3StatePod(oc)
			e2e.Logf("Checking IPE sensor metrics on metal3 pod %s for %d Redfish/iDRAC BMHs", metal3Pod, len(redfishHosts))
			verifyIPESensorMetrics(oc, metal3Pod, redfishHosts)
		})

		g.It("Author:jhajyahy-Medium-90682-Verify cluster monitoring scrapes IPE metrics [Serial]", func() {
			g.By("Wait for platform Prometheus to scrape metal3-state metrics")
			waitForMetal3StateUp(oc)
			e2e.Logf("Scrape target job=metal3-state is up")

			redfishHosts := deployedRedfishBareMetalHosts(oc)
			if len(redfishHosts) == 0 {
				e2e.Logf("No deployed Redfish BareMetalHosts; skipping per-host hardware payload check")
				return
			}

			g.By("Verify platform Prometheus scraped an IPE hardware payload series for every deployed Redfish BMH")
			e2e.Logf("Checking hardware payload series for %d deployed Redfish BMHs", len(redfishHosts))
			waitForIPESeriesForHosts(oc, redfishHosts, metal3PodStartTime(oc, getMetal3StatePod(oc)), 5*time.Minute)
		})

		g.It("Author:jhajyahy-Medium-91036-Verify sensorCollectionInterval is validated and applied to Ironic [Serial]", func() {
			originalInterval := getPrometheusExporterField(oc, "sensorCollectionInterval")
			effectiveOriginal := originalInterval
			if effectiveOriginal == "" {
				effectiveOriginal = ipeDefaultSensorInterval
			}
			e2e.Logf("Original sensorCollectionInterval: %q (effective %s)", originalInterval, effectiveOriginal)

			g.By("Verify CBO passes the configured interval to Ironic")
			metal3Pod := getMetal3StatePod(oc)
			o.Expect(metal3IronicEnv(oc, metal3Pod, "OS_SENSOR_DATA__INTERVAL")).To(o.Equal(effectiveOriginal), "expected OS_SENSOR_DATA__INTERVAL to match spec.prometheusExporter.sensorCollectionInterval")

			// Registered before the first patch, so a regression that accepts
			// 59 still gets restored.
			defer func() {
				current := getPrometheusExporterField(oc, "sensorCollectionInterval")
				if current == originalInterval {
					return
				}
				g.By("Restore original sensorCollectionInterval")
				// Nothing here may fail before the patch: the restore must
				// apply even when metal3-ironic is crash-looping.
				podBeforeRestore, _, perr := currentMetal3Pod(oc)
				restorePrometheusExporterField(oc, "sensorCollectionInterval", originalInterval)
				if perr == nil && podBeforeRestore != "" {
					waitForMetal3PodRecreated(oc, podBeforeRestore, "restoring sensorCollectionInterval")
				}
			}()

			g.By("Verify the API rejects an interval below 60 seconds")
			out, err := patchPrometheusExporterField(oc, "sensorCollectionInterval", "59")
			o.Expect(err).To(o.HaveOccurred(), "expected sensorCollectionInterval=59 to be rejected, got: %s", out)
			o.Expect(out).To(o.ContainSubstring("60"), "expected rejection to mention the 60s minimum, got: %s", out)
			o.Expect(getPrometheusExporterField(oc, "sensorCollectionInterval")).To(o.Equal(originalInterval), "rejected patch must not change the interval")

			// 120 and 180 both differ from the 160 s in ironic.conf by more
			// than the cadence tolerance, so the check below tells them apart.
			newInterval := "120"
			if effectiveOriginal == newInterval {
				newInterval = "180"
			}
			newSeconds, err := strconv.Atoi(newInterval)
			o.Expect(err).NotTo(o.HaveOccurred())

			g.By("Set sensorCollectionInterval to " + newInterval)
			_, err = patchPrometheusExporterField(oc, "sensorCollectionInterval", newInterval)
			o.Expect(err).NotTo(o.HaveOccurred(), "failed to patch sensorCollectionInterval to %s", newInterval)
			metal3Pod = waitForMetal3PodRecreated(oc, metal3Pod, "changing sensorCollectionInterval")
			o.Expect(metal3IronicEnv(oc, metal3Pod, "OS_SENSOR_DATA__INTERVAL")).To(o.Equal(newInterval), "expected OS_SENSOR_DATA__INTERVAL to follow the new interval")

			g.By("Verify Ironic runs sensor collection every " + newInterval + " seconds")
			waitForSensorCycleInterval(oc, metal3Pod, time.Duration(newSeconds)*time.Second)

			g.By("Verify cluster baremetal operator is available")
			cboStatus, err := checkOperator(oc, "baremetal")
			o.Expect(err).NotTo(o.HaveOccurred(), "failed to check baremetal ClusterOperator")
			o.Expect(cboStatus).To(o.BeTrue(), "expected baremetal ClusterOperator Available")
		})

		g.It("Author:jhajyahy-Medium-91037-Verify disableDefaultPrometheusRules removes only the default PrometheusRule [Serial]", func() {
			originalDisable := getPrometheusExporterField(oc, "disableDefaultPrometheusRules")
			e2e.Logf("Original disableDefaultPrometheusRules: %q", originalDisable)
			metal3Pod := getMetal3StatePod(oc)

			defer func() {
				g.By("Restore original disableDefaultPrometheusRules")
				restorePrometheusExporterField(oc, "disableDefaultPrometheusRules", originalDisable)
				if originalDisable == "true" {
					waitForIPEPrometheusRuleState(oc, false)
				} else {
					waitForIPEPrometheusRuleState(oc, true)
					waitForMetal3DefaultAlertRules(oc)
				}
			}()

			g.By("Disable default PrometheusRules")
			_, err := patchPrometheusExporterField(oc, "disableDefaultPrometheusRules", "true")
			o.Expect(err).NotTo(o.HaveOccurred(), "failed to patch disableDefaultPrometheusRules=true")

			g.By("Verify PrometheusRule is removed while ServiceMonitor and metrics port stay")
			waitForIPEPrometheusRuleState(oc, false)

			g.By("Verify platform Prometheus unloaded the metal3-defaults rule groups")
			waitForMetal3DefaultRulesUnloaded(oc)

			g.By("Verify metrics are still scraped and the metal3 pod was not restarted")
			waitForMetal3StateUp(oc)
			o.Expect(getMetal3StatePod(oc)).To(o.Equal(metal3Pod), "toggling default rules must not restart the metal3 pod")

			g.By("Re-enable default PrometheusRules")
			_, err = patchPrometheusExporterField(oc, "disableDefaultPrometheusRules", "false")
			o.Expect(err).NotTo(o.HaveOccurred(), "failed to patch disableDefaultPrometheusRules=false")
			waitForIPEPrometheusRuleState(oc, true)
			waitForMetal3DefaultAlertRules(oc)
		})

		// Detaches a worker BMH for about 15 minutes.
		g.It("Author:jhajyahy-Longduration-NonPreRelease-Medium-91038-Verify BaremetalStaleMetrics fires only for the host that stopped reporting [Disruptive]", func() {
			if defaultRulesDisabled(oc) {
				g.Skip("disableDefaultPrometheusRules is true, so BaremetalStaleMetrics is not deployed")
			}
			redfishHosts := deployedRedfishBareMetalHosts(oc)
			var target string
			var targetHost bmhInfo
			for _, h := range redfishHosts {
				// Only detach workers; never take a control-plane host out of
				// Ironic. A control-plane host replaced through the Machine
				// API is also "provisioned", so check its Machine's role.
				if h.ProvisioningState != "provisioned" {
					continue
				}
				role, err := bmhMachineRole(oc, h.ConsumerName)
				if err != nil {
					// Another host may still qualify; one with an unreadable
					// Machine is just not a candidate.
					e2e.Logf("Not considering BMH %s: %v", h.Name, err)
					continue
				}
				if role == "worker" {
					target = h.Name
					targetHost = h
					break
				}
			}
			if target == "" {
				g.Skip("No provisioned Redfish BareMetalHost backing a worker Machine to detach")
			}
			e2e.Logf("Target BMH for stale-metrics check: %s", target)

			g.By("Verify the target host currently reports hardware metrics")
			waitForIPESeriesForHosts(oc, []bmhInfo{targetHost}, metal3PodStartTime(oc, getMetal3StatePod(oc)), 5*time.Minute)
			// Pending alerts count too: a host that stopped reporting shortly
			// before the test would start firing during the wait below.
			preFiring := staleAlertNodesWithRetry(oc, "firing|pending")
			for _, n := range preFiring {
				o.Expect(ipeNodeNameMatchesBMH(n, target)).To(o.BeFalse(), "BaremetalStaleMetrics already firing or pending for %s before the test", target)
			}
			e2e.Logf("BaremetalStaleMetrics firing or pending before detach: %v", preFiring)

			defer func() {
				g.By("Re-attach the target BMH")
				setBMHDetached(oc, target, false)
				waitForBMHOperationalStatus(oc, target, "OK")
				waitForBMHState(oc, target, "provisioned")
			}()

			g.By("Detach the target BMH so Ironic stops collecting its sensor data")
			setBMHDetached(oc, target, true)
			waitForBMHOperationalStatus(oc, target, "detached")

			g.By("Wait for BaremetalStaleMetrics to fire for the target host only")
			// 300s stale threshold + 5m 'for' + scrape/evaluation slack.
			err := wait.PollUntilContextTimeout(context.Background(), 30*time.Second, 20*time.Minute, true, func(context.Context) (bool, error) {
				firing, qerr := staleAlertNodes(oc, "firing")
				if qerr != nil {
					e2e.Logf("%v", qerr)
					return false, nil
				}
				targetFiring := false
				for _, n := range firing {
					if ipeNodeNameMatchesBMH(n, target) {
						targetFiring = true
						continue
					}
					preExisting := false
					for _, p := range preFiring {
						if p == n {
							preExisting = true
						}
					}
					if !preExisting {
						return false, fmt.Errorf("BaremetalStaleMetrics fired for %s, which is still attached", n)
					}
				}
				e2e.Logf("BaremetalStaleMetrics firing: %v (target firing=%v)", firing, targetFiring)
				return targetFiring, nil
			})
			compat_otp.AssertWaitPollNoErr(err, fmt.Sprintf("BaremetalStaleMetrics did not fire for detached BMH %s", target))

			g.By("Re-attach the target BMH and wait for a fresh payload from it")
			// The alert also clears if the series disappears, so require the
			// target to report again before checking that the alert resolved.
			reattachedAt := prometheusNow(oc)
			setBMHDetached(oc, target, false)
			waitForBMHOperationalStatus(oc, target, "OK")
			waitForIPESeriesForHosts(oc, []bmhInfo{targetHost}, reattachedAt, 10*time.Minute)

			g.By("Verify BaremetalStaleMetrics resolved for the target host")
			err = wait.PollUntilContextTimeout(context.Background(), 30*time.Second, 10*time.Minute, true, func(context.Context) (bool, error) {
				firing, qerr := staleAlertNodes(oc, "firing")
				if qerr != nil {
					e2e.Logf("%v", qerr)
					return false, nil
				}
				for _, n := range firing {
					if ipeNodeNameMatchesBMH(n, target) {
						e2e.Logf("BaremetalStaleMetrics still firing for %s", target)
						return false, nil
					}
				}
				return true, nil
			})
			compat_otp.AssertWaitPollNoErr(err, fmt.Sprintf("BaremetalStaleMetrics did not resolve for re-attached BMH %s", target))
		})
	})
})
