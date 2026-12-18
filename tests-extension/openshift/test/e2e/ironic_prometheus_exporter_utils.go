package baremetal

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	g "github.com/onsi/ginkgo/v2"
	o "github.com/onsi/gomega"
	exutil "github.com/openshift/origin/test/extended/util"
	compat_otp "github.com/openshift/origin/test/extended/util/compat_otp"
	"k8s.io/apimachinery/pkg/util/wait"
	e2e "k8s.io/kubernetes/test/e2e/framework"
)

const (
	ipeServiceMonitorName = "metal3-ironic-prometheus-exporter"
	ipePrometheusRuleName = "metal3-defaults"
	ipeMetricsPort        = "9608"
	ipeContainerName      = "metal3-ironic-prometheus-exporter"
	// Value of OS_SENSOR_DATA__INTERVAL when spec.prometheusExporter.sensorCollectionInterval
	// is unset (CRD default).
	ipeDefaultSensorInterval = "60"
	// Hardware payload series produced by IPE from Ironic BMC notifications.
	// ironic_* process timings on :9608 are not sufficient — those exist even
	// when get_sensors_data fails.
	ipeHardwarePayloadMetric = "baremetal_last_payload_timestamp_seconds"
	// Timestamp IPE exports from the conductor payload that Ironic sends at
	// the start of every sensor collection cycle, with or without nodes.
	ipeConductorPayloadMetric = "conductor_service_last_payload_timestamp_seconds"
	// IPE metrics endpoint, as served through the metal3-state service.
	ipeMetricsURL = "http://metal3-state.openshift-machine-api.svc:" + ipeMetricsPort + "/metrics"
	// How long BMHs must stay at their recorded state after the metal3
	// rollout, so the check covers BMO re-registering hosts with the new
	// Ironic (TC-IPE-046).
	bmhSettleHold = 3 * time.Minute
)

var (
	// Matches a "> 300" comparison exactly, so "> 3000" does not pass.
	staleThresholdRe = regexp.MustCompile(`>\s*300(\D|$)`)
	// Redfish sensor series that IPE's Redfish parser produces.
	ipeSensorMetricRe = regexp.MustCompile(`^baremetal_((temperature|power|fan|drive)_status|temp_\w+_celsius)[{ ]`)
	// BMC address schemes that BMO maps to the redfish or idrac Ironic
	// driver; IPE parses both payloads as Redfish (test plan section 2.3.1).
	redfishBMCSchemes = map[string]bool{
		"redfish":              true,
		"redfish-virtualmedia": true,
		"redfish-uefihttp":     true,
		"ilo5-redfish":         true,
		"ilo5-virtualmedia":    true,
		"idrac-redfish":        true,
		"idrac-virtualmedia":   true,
	}
	// BMH provisioning states in which a host stays put unless something
	// acts on it. TC-IPE-046 tracks only these.
	bmhSteadyStates = map[string]bool{
		"provisioned":            true,
		"externally provisioned": true,
		"available":              true,
		"ready":                  true,
		"unmanaged":              true,
	}
	// node_name label of an IPE series.
	ipeNodeNameLabelRe = regexp.MustCompile(`node_name="([^"]*)"`)
)

// ocStdout runs an oc command and returns its stdout only. CLI.Output()
// merges stderr into the result, so a client-side throttling notice or a
// deprecation warning would corrupt anything parsed from it.
func ocStdout(cmd *exutil.CLI) (string, error) {
	stdout, _, err := cmd.Outputs()
	return strings.TrimSpace(stdout), err
}

func execInMetal3Ironic(oc *exutil.CLI, pod, command string) (string, error) {
	return ocStdout(oc.AsAdmin().WithoutNamespace().Run("exec").Args("-n", machineAPINamespace, pod, "-c", "metal3-ironic", "--", "/bin/sh", "-c", command))
}

// bmhInfo is the subset of BareMetalHost fields the IPE tests compare.
type bmhInfo struct {
	Name              string
	ProvisioningState string
	OperationalStatus string
	BMCAddress        string
	InspectStart      string
	// Ironic node UUID.
	ProvisioningID string
	// Name of the Machine that consumes the host, if any.
	ConsumerName string
}

// bmhList is the subset of "oc get bmh -o json" the IPE tests read.
type bmhList struct {
	Items []struct {
		Metadata struct {
			Name string `json:"name"`
		} `json:"metadata"`
		Spec struct {
			BMC struct {
				Address string `json:"address"`
			} `json:"bmc"`
			ConsumerRef struct {
				Name string `json:"name"`
			} `json:"consumerRef"`
		} `json:"spec"`
		Status struct {
			OperationalStatus string `json:"operationalStatus"`
			Provisioning      struct {
				State string `json:"state"`
				ID    string `json:"ID"`
			} `json:"provisioning"`
			OperationHistory struct {
				Inspect struct {
					Start string `json:"start"`
				} `json:"inspect"`
			} `json:"operationHistory"`
		} `json:"status"`
	} `json:"items"`
}

// listBareMetalHosts returns all BMHs in openshift-machine-api.
func listBareMetalHosts(oc *exutil.CLI) ([]bmhInfo, error) {
	out, err := ocStdout(oc.AsAdmin().Run("get").Args("bmh", "-n", machineAPINamespace, "-o=json"))
	if err != nil {
		return nil, fmt.Errorf("failed to list BareMetalHosts: %w", err)
	}
	var list bmhList
	if err := json.Unmarshal([]byte(out), &list); err != nil {
		return nil, fmt.Errorf("failed to parse BareMetalHost list: %w", err)
	}
	hosts := make([]bmhInfo, 0, len(list.Items))
	for _, item := range list.Items {
		hosts = append(hosts, bmhInfo{
			Name:              item.Metadata.Name,
			ProvisioningState: item.Status.Provisioning.State,
			OperationalStatus: item.Status.OperationalStatus,
			BMCAddress:        item.Spec.BMC.Address,
			InspectStart:      item.Status.OperationHistory.Inspect.Start,
			ProvisioningID:    item.Status.Provisioning.ID,
			ConsumerName:      item.Spec.ConsumerRef.Name,
		})
	}
	return hosts, nil
}

// isDeployedBMH reports whether Ironic holds the node in the active state.
// Ironic only collects sensor data for active (deployed) nodes; BMO adopts
// externally provisioned hosts (control plane) into active as well. A
// detached host keeps its provisioning state but has no Ironic node.
func isDeployedBMH(h bmhInfo) bool {
	return (h.ProvisioningState == "provisioned" || h.ProvisioningState == "externally provisioned") &&
		h.OperationalStatus != "detached"
}

// isRedfishBMH reports whether the BMH's BMC address scheme maps to a driver
// whose sensor payload IPE parses as Redfish. A "+http"/"+https" transport
// suffix on the scheme is ignored.
func isRedfishBMH(h bmhInfo) bool {
	scheme, _, found := strings.Cut(h.BMCAddress, "://")
	if !found {
		return false
	}
	scheme, _, _ = strings.Cut(scheme, "+")
	return redfishBMCSchemes[strings.ToLower(scheme)]
}

func deployedBareMetalHosts(oc *exutil.CLI) []bmhInfo {
	hosts, err := listBareMetalHosts(oc)
	// A listing failure must fail the test, not look like "no deployed hosts"
	// and turn sensor checks into skips.
	o.Expect(err).NotTo(o.HaveOccurred(), "failed to list BareMetalHosts")
	var deployed []bmhInfo
	for _, h := range hosts {
		if isDeployedBMH(h) {
			deployed = append(deployed, h)
		}
	}
	return deployed
}

func deployedRedfishBareMetalHosts(oc *exutil.CLI) []bmhInfo {
	var hosts []bmhInfo
	for _, h := range deployedBareMetalHosts(oc) {
		if isRedfishBMH(h) {
			hosts = append(hosts, h)
		}
	}
	return hosts
}

// bmhMachineRole returns the cluster-api-machine-role label of the Machine
// that consumes a BMH, or "" if there is none.
func bmhMachineRole(oc *exutil.CLI, machine string) (string, error) {
	if machine == "" {
		return "", nil
	}
	role, err := ocStdout(oc.AsAdmin().Run("get").Args("machines.machine.openshift.io", machine, "-n", machineAPINamespace,
		`-o=jsonpath={.metadata.labels.machine\.openshift\.io/cluster-api-machine-role}`))
	if err != nil {
		return "", fmt.Errorf("failed to get role of Machine %s: %w", machine, err)
	}
	return strings.TrimSpace(role), nil
}

// bmhSnapshot maps BMH name to the state that must not change when IPE is
// toggled (TC-IPE-046). It tracks hosts in a steady provisioning state
// with operationalStatus OK, so the check can require OK afterwards: a
// host that is already in error, or detached, cannot show whether IPE
// disrupted it. Right after an earlier metal3 rollout BMO may still report
// hosts as "error" while it re-registers them, so it first waits up to 5
// minutes for steady hosts in error to recover; other statuses (detached,
// discovered, ...) do not resolve on their own and are not waited for.
// The result may be empty, for example on a cluster without BMHs; callers
// skip the check then.
func bmhSnapshot(oc *exutil.CLI) map[string]bmhInfo {
	var hosts []bmhInfo
	err := wait.PollUntilContextTimeout(context.Background(), 15*time.Second, 5*time.Minute, true, func(context.Context) (bool, error) {
		list, lerr := listBareMetalHosts(oc)
		if lerr != nil {
			e2e.Logf("%v", lerr)
			return false, nil
		}
		hosts = list
		for _, h := range list {
			if bmhSteadyStates[h.ProvisioningState] && h.OperationalStatus == "error" {
				e2e.Logf("BMH %s is %q with operationalStatus error, waiting for it to recover", h.Name, h.ProvisioningState)
				return false, nil
			}
		}
		return true, nil
	})
	if err != nil {
		o.Expect(hosts).NotTo(o.BeNil(), "failed to list BareMetalHosts for snapshot")
		e2e.Logf("Not every steady BMH recovered from operationalStatus error within 5 minutes; tracking only those at OK")
	}
	snap := make(map[string]bmhInfo, len(hosts))
	for _, h := range hosts {
		// A host already moving between states (inspecting, provisioning,
		// ...) would change for reasons unrelated to IPE.
		if !bmhSteadyStates[h.ProvisioningState] || h.OperationalStatus != "OK" {
			e2e.Logf("Not tracking BMH %s: state %q, operationalStatus %q", h.Name, h.ProvisioningState, h.OperationalStatus)
			continue
		}
		snap[h.Name] = h
	}
	return snap
}

// waitForBMHsUnchanged waits until every BMH in the snapshot (all of them
// recorded at operationalStatus OK) is present, at its snapshot
// provisioning state and at OK, for a continuous hold window, and fails
// immediately if any host was re-inspected. The metal3 pod restart makes
// BMO re-register hosts with the new Ironic, so a short transition is
// tolerated; the hold window keeps the check from passing before BMO has
// reacted.
func waitForBMHsUnchanged(oc *exutil.CLI, before map[string]bmhInfo, hold, timeout time.Duration) {
	var stableSince time.Time
	err := wait.PollUntilContextTimeout(context.Background(), 15*time.Second, timeout, true, func(context.Context) (bool, error) {
		hosts, lerr := listBareMetalHosts(oc)
		if lerr != nil {
			// Nothing was observed, so this period cannot count towards
			// the hold window.
			e2e.Logf("%v", lerr)
			stableSince = time.Time{}
			return false, nil
		}
		settled := true
		seen := make(map[string]bool, len(hosts))
		for _, h := range hosts {
			prev, ok := before[h.Name]
			if !ok {
				continue
			}
			seen[h.Name] = true
			if h.InspectStart != prev.InspectStart {
				return false, fmt.Errorf("BMH %s was re-inspected (inspect start %q -> %q)", h.Name, prev.InspectStart, h.InspectStart)
			}
			if h.ProvisioningState != prev.ProvisioningState || h.OperationalStatus != "OK" {
				e2e.Logf("BMH %s not settled: state %q/%q, want %q/OK", h.Name, h.ProvisioningState, h.OperationalStatus, prev.ProvisioningState)
				settled = false
			}
		}
		for name := range before {
			if !seen[name] {
				e2e.Logf("BMH %s from the snapshot is missing", name)
				settled = false
			}
		}
		if !settled {
			stableSince = time.Time{}
			return false, nil
		}
		if stableSince.IsZero() {
			stableSince = time.Now()
		}
		if held := time.Since(stableSince); held < hold {
			e2e.Logf("BMHs at their recorded state for %s of %s", held.Round(time.Second), hold)
			return false, nil
		}
		return true, nil
	})
	compat_otp.AssertWaitPollNoErr(err, "BareMetalHosts did not return to their pre-IPE state")
}

func metal3PodContainerNames(oc *exutil.CLI, pod string) []string {
	out, err := ocStdout(oc.AsAdmin().Run("get").Args("pod", pod, "-n", machineAPINamespace, "-o=jsonpath={.spec.containers[*].name}"))
	o.Expect(err).NotTo(o.HaveOccurred(), "failed to get containers of pod %s", pod)
	return strings.Fields(out)
}

// ipeHostMetrics is what the IPE metrics endpoint shows for one node.
type ipeHostMetrics struct {
	// baremetal_last_payload_timestamp_seconds, 0 if absent.
	Timestamp float64
	// Whether there is at least one Redfish sensor series for the node.
	HasSensor bool
}

// ipeMetrics is a parsed scrape of the IPE metrics endpoint.
type ipeMetrics struct {
	Hosts map[string]ipeHostMetrics // keyed by node_name
	// conductor_service_last_payload_timestamp_seconds, 0 if absent.
	ConductorTimestamp float64
}

func metricValue(line string) (float64, bool) {
	fields := strings.Fields(line)
	if len(fields) < 2 {
		return 0, false
	}
	v, err := strconv.ParseFloat(fields[len(fields)-1], 64)
	return v, err == nil
}

// parseIPEMetrics parses the Prometheus text served by IPE.
func parseIPEMetrics(text string) ipeMetrics {
	m := ipeMetrics{Hosts: map[string]ipeHostMetrics{}}
	for _, line := range strings.Split(text, "\n") {
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, ipeConductorPayloadMetric+"{") || strings.HasPrefix(line, ipeConductorPayloadMetric+" ") {
			if v, ok := metricValue(line); ok && v > m.ConductorTimestamp {
				m.ConductorTimestamp = v
			}
			continue
		}
		label := ipeNodeNameLabelRe.FindStringSubmatch(line)
		if label == nil {
			continue
		}
		h := m.Hosts[label[1]]
		if strings.HasPrefix(line, ipeHardwarePayloadMetric+"{") {
			if v, ok := metricValue(line); ok {
				h.Timestamp = v
			}
		}
		if ipeSensorMetricRe.MatchString(line) {
			h.HasSensor = true
		}
		m.Hosts[label[1]] = h
	}
	return m
}

// scrapeIPEMetrics issues a GET against the IPE metrics endpoint.
func scrapeIPEMetrics(oc *exutil.CLI, pod string) (ipeMetrics, error) {
	out, err := execInMetal3Ironic(oc, pod, "curl -sf --max-time 30 "+ipeMetricsURL)
	if err != nil {
		return ipeMetrics{}, fmt.Errorf("failed to GET %s: %w", ipeMetricsURL, err)
	}
	return parseIPEMetrics(out), nil
}

// verifyIPESensorMetrics implements TC-IPE-052 through the public metrics
// endpoint only. Within two collection intervals, at least one of the given
// deployed Redfish/iDRAC hosts must show a baremetal_last_payload_timestamp_seconds
// newer than both its value and the cluster time before the window,
// together with at least one Redfish sensor
// series. IPE exports the timestamp even when it parses no sensors, and
// keeps serving the last payload of a node, so neither a timestamp alone
// nor an unchanged series passes.
func verifyIPESensorMetrics(oc *exutil.CLI, pod string, hosts []bmhInfo) {
	o.Expect(metal3IronicEnv(oc, pod, "SEND_SENSOR_DATA")).To(o.Equal("true"), "expected CBO to set SEND_SENSOR_DATA=true in metal3-ironic when IPE is enabled")
	interval, err := strconv.Atoi(metal3IronicEnv(oc, pod, "OS_SENSOR_DATA__INTERVAL"))
	o.Expect(err).NotTo(o.HaveOccurred(), "OS_SENSOR_DATA__INTERVAL is not a number")

	// A node can be missing from the baseline (a fresh pod has no payloads
	// yet), so a fresh payload must also be newer than the cluster time at
	// the baseline.
	var baseline ipeMetrics
	err = wait.PollUntilContextTimeout(context.Background(), 5*time.Second, 2*time.Minute, true, func(context.Context) (bool, error) {
		var serr error
		baseline, serr = scrapeIPEMetrics(oc, pod)
		if serr != nil {
			e2e.Logf("%v", serr)
			return false, nil
		}
		return true, nil
	})
	compat_otp.AssertWaitPollNoErr(err, "IPE metrics endpoint did not answer")
	baselineAt := float64(prometheusNow(oc).Unix())

	timeout := 2*time.Duration(interval)*time.Second + time.Minute
	e2e.Logf("Watching %s for up to %s (interval %ds)", ipeMetricsURL, timeout, interval)
	err = wait.PollUntilContextTimeout(context.Background(), 15*time.Second, timeout, false, func(context.Context) (bool, error) {
		now, serr := scrapeIPEMetrics(oc, pod)
		if serr != nil {
			e2e.Logf("%v", serr)
			return false, nil
		}
		for _, h := range hosts {
			for node, m := range now.Hosts {
				if !ipeNodeNameMatchesBMH(node, h.Name) {
					continue
				}
				prev := baseline.Hosts[node].Timestamp
				if m.HasSensor && m.Timestamp > prev && m.Timestamp > baselineAt {
					e2e.Logf("BMH %s: payload timestamp %v -> %v with Redfish sensor series", h.Name, prev, m.Timestamp)
					return true, nil
				}
				e2e.Logf("BMH %s: payload timestamp %v (was %v), sensor series=%v", h.Name, m.Timestamp, prev, m.HasSensor)
			}
		}
		return false, nil
	})
	compat_otp.AssertWaitPollNoErr(err, "No Redfish/iDRAC host got a fresh payload with sensor series on the IPE metrics endpoint")
}

// waitForSensorCycleInterval checks that Ironic runs sensor collection at
// the given interval. Ironic sends a conductor payload at the start of
// every cycle, and IPE exports its timestamp; the check polls the metrics
// endpoint every 15 s and waits for three consecutive values that are the
// interval apart. Ironic schedules each cycle from the start of the
// previous one, but a cycle that runs longer than the interval (for
// example a BMC that does not answer) delays the next one, so an
// out-of-band gap restarts the count from its later value instead of
// failing at once; a wrong interval never produces three values in a row
// and times out. A cycle hidden by failed scrapes leaves a gap of two real
// intervals, which falls inside the accepted band when the real interval
// is about half the expected one (between (interval-10s)/2 and
// (interval+30s)/2). Hiding such a cycle needs at least (interval-10s)/2
// without a successful scrape, so after a gap that long the values seen
// so far are cleared; a shorter outage, such as one failed exec, cannot
// hide an aliasing cycle and keeps the count.
func waitForSensorCycleInterval(oc *exutil.CLI, pod string, interval time.Duration) {
	const below, above = 10 * time.Second, 30 * time.Second
	seen := map[float64]bool{}
	var lastGaps []string
	var lastOK time.Time
	err := wait.PollUntilContextTimeout(context.Background(), 15*time.Second, 4*interval+3*time.Minute, true, func(context.Context) (bool, error) {
		m, serr := scrapeIPEMetrics(oc, pod)
		if serr != nil {
			e2e.Logf("%v", serr)
			return false, nil
		}
		if unseen := time.Since(lastOK); !lastOK.IsZero() && unseen >= (interval-below)/2 && len(seen) > 0 {
			e2e.Logf("No successful scrape for %s, a cycle may have been missed; restarting the count", unseen.Round(time.Second))
			seen = map[float64]bool{}
		}
		lastOK = time.Now()
		if m.ConductorTimestamp > 0 {
			seen[m.ConductorTimestamp] = true
		}
		var stamps []float64
		for t := range seen {
			stamps = append(stamps, t)
		}
		sort.Float64s(stamps)
		for i := 1; i < len(stamps); i++ {
			gap := time.Duration(stamps[i]-stamps[i-1]) * time.Second
			if gap < interval-below || gap > interval+above {
				lastGaps = append(lastGaps, gap.String())
				if len(lastGaps) > 10 {
					lastGaps = lastGaps[len(lastGaps)-10:]
				}
				e2e.Logf("Sensor collection cycles %s apart, want %s (-%s/+%s); restarting the count from %v", gap, interval, below, above, stamps[i])
				seen = map[float64]bool{stamps[i]: true}
				return false, nil
			}
		}
		if len(stamps) < 3 {
			e2e.Logf("Seen %d consecutive sensor collection cycles, waiting for 3", len(stamps))
			return false, nil
		}
		e2e.Logf("%s advanced at %v, every %s", ipeConductorPayloadMetric, stamps, interval)
		return true, nil
	})
	compat_otp.AssertWaitPollNoErr(err, fmt.Sprintf("Ironic did not run three consecutive sensor collection cycles %s apart (out-of-band gaps seen: %v)", interval, lastGaps))
}

// prometheusNow returns the platform Prometheus server's current time, so
// that it can be compared with payload timestamps without local clock skew.
func prometheusNow(oc *exutil.CLI) time.Time {
	var now time.Time
	err := wait.PollUntilContextTimeout(context.Background(), 5*time.Second, 2*time.Minute, true, func(context.Context) (bool, error) {
		resp, err := queryPrometheus(oc, "vector(time())")
		if err != nil {
			e2e.Logf("Failed to query Prometheus time: %v", err)
			return false, nil
		}
		if len(resp.Data.Result) == 0 || len(resp.Data.Result[0].Value) != 2 {
			e2e.Logf("Unexpected vector(time()) result: %+v", resp.Data.Result)
			return false, nil
		}
		v, ok := resp.Data.Result[0].Value[1].(string)
		if !ok {
			e2e.Logf("vector(time()) value is not a string: %v", resp.Data.Result[0].Value[1])
			return false, nil
		}
		f, err := strconv.ParseFloat(v, 64)
		if err != nil {
			e2e.Logf("vector(time()) value %q is not a number", v)
			return false, nil
		}
		now = time.Unix(int64(f), 0)
		return true, nil
	})
	compat_otp.AssertWaitPollNoErr(err, "Failed to read the time from Prometheus")
	return now
}

// waitForMetal3StateUp waits until platform Prometheus reports the
// metal3-state scrape target up. Filtering on "== 1" keeps a first sample
// of 0 right after a rollout from being taken as the answer.
func waitForMetal3StateUp(oc *exutil.CLI) {
	waitForPrometheusQuery(oc, `up{job="metal3-state"} == 1`, 3*time.Minute)
}

func getPrometheusExporterEnabled(oc *exutil.CLI) string {
	state, err := ocStdout(oc.AsAdmin().Run("get").Args("provisioning", "provisioning-configuration", "-o=jsonpath={.spec.prometheusExporter.enabled}"))
	o.Expect(err).NotTo(o.HaveOccurred(), "failed to read spec.prometheusExporter.enabled")
	return state
}

func patchPrometheusExporter(oc *exutil.CLI, enabled bool) {
	patch := fmt.Sprintf(`{"spec":{"prometheusExporter":{"enabled":%t}}}`, enabled)
	err := oc.AsAdmin().Run("patch").Args("provisioning", "provisioning-configuration", "--type=merge", "-p", patch).Execute()
	o.Expect(err).NotTo(o.HaveOccurred(), "failed to patch spec.prometheusExporter.enabled=%t", enabled)
}

func restorePrometheusExporter(oc *exutil.CLI, originalExporterState string) {
	var patch string
	if originalExporterState == "" || originalExporterState == "false" {
		e2e.Logf("Restoring prometheusExporter to disabled state")
		patch = `{"spec":{"prometheusExporter":{"enabled":false}}}`
	} else if originalExporterState == "true" {
		e2e.Logf("Restoring prometheusExporter to enabled state")
		patch = `{"spec":{"prometheusExporter":{"enabled":true}}}`
	} else {
		g.Fail(fmt.Sprintf("cannot restore unrecognised spec.prometheusExporter.enabled value %q", originalExporterState))
	}

	// Unset and false both mean disabled, so only a change between enabled
	// and disabled makes CBO roll out the metal3 pod.
	// Nothing here may fail before the patch: teardown must restore the
	// setting even when the metal3 pod is unhealthy.
	podBefore := ""
	current, cerr := ocStdout(oc.AsAdmin().Run("get").Args("provisioning", "provisioning-configuration", "-o=jsonpath={.spec.prometheusExporter.enabled}"))
	if cerr == nil && (current == "true") != (originalExporterState == "true") {
		if pod, _, perr := currentMetal3Pod(oc); perr == nil {
			podBefore = pod
		}
	}
	if podBefore == "" {
		e2e.Logf("Not waiting for a metal3 rollout after the restore (no change expected, or the current pod could not be read)")
	}
	restoreErr := oc.AsAdmin().Run("patch").Args("provisioning", "provisioning-configuration", "--type=merge", "-p", patch).Execute()
	o.Expect(restoreErr).NotTo(o.HaveOccurred(), "failed to restore prometheusExporter state")
	if podBefore != "" {
		waitForMetal3PodRecreated(oc, podBefore, "restoring prometheusExporter")
	}
}

// ipeMonitoringState is what CBO has deployed for IPE monitoring.
type ipeMonitoringState struct {
	ServiceMonitor bool
	PrometheusRule bool
	// metal3-state service "metrics" port, "" if absent.
	MetricsPort string
}

// getIPEMonitoringState reads the IPE monitoring resources. A failed query
// returns an error rather than looking like an absent resource.
func getIPEMonitoringState(oc *exutil.CLI) (ipeMonitoringState, error) {
	var st ipeMonitoringState
	sm, err := ocStdout(oc.AsAdmin().Run("get").Args("servicemonitor", ipeServiceMonitorName, "-n", machineAPINamespace, "--ignore-not-found", "-o=name"))
	if err != nil {
		return st, fmt.Errorf("failed to get ServiceMonitor %s: %w", ipeServiceMonitorName, err)
	}
	pr, err := ocStdout(oc.AsAdmin().Run("get").Args("prometheusrule", ipePrometheusRuleName, "-n", machineAPINamespace, "--ignore-not-found", "-o=name"))
	if err != nil {
		return st, fmt.Errorf("failed to get PrometheusRule %s: %w", ipePrometheusRuleName, err)
	}
	port, err := ocStdout(oc.AsAdmin().Run("get").Args("svc", "metal3-state", "-n", machineAPINamespace, `-o=jsonpath={.spec.ports[?(@.name=="metrics")].port}`))
	if err != nil {
		return st, fmt.Errorf("failed to get metal3-state metrics port: %w", err)
	}
	st.ServiceMonitor = strings.Contains(sm, "/"+ipeServiceMonitorName)
	st.PrometheusRule = strings.Contains(pr, "/"+ipePrometheusRuleName)
	st.MetricsPort = strings.TrimSpace(port)
	return st, nil
}

// defaultRulesDisabled reports whether spec.prometheusExporter.disableDefaultPrometheusRules
// is set, in which case CBO does not deploy the metal3-defaults PrometheusRule.
func defaultRulesDisabled(oc *exutil.CLI) bool {
	var disabled bool
	err := wait.PollUntilContextTimeout(context.Background(), 5*time.Second, time.Minute, true, func(context.Context) (bool, error) {
		v, rerr := readPrometheusExporterField(oc, "disableDefaultPrometheusRules")
		if rerr != nil {
			e2e.Logf("%v", rerr)
			return false, nil
		}
		disabled = v == "true"
		return true, nil
	})
	compat_otp.AssertWaitPollNoErr(err, "could not read spec.prometheusExporter.disableDefaultPrometheusRules")
	return disabled
}

// waitForIPEMonitoringResources waits for the IPE monitoring resources to be
// created (wantPresent) or removed. When present, the PrometheusRule is
// expected only if the default rules are not disabled.
func waitForIPEMonitoringResources(oc *exutil.CLI, wantPresent bool) {
	wantRule := false
	err := wait.PollUntilContextTimeout(context.Background(), 5*time.Second, 180*time.Second, true, func(context.Context) (bool, error) {
		if wantPresent {
			v, rerr := readPrometheusExporterField(oc, "disableDefaultPrometheusRules")
			if rerr != nil {
				e2e.Logf("%v", rerr)
				return false, nil
			}
			wantRule = v != "true"
		}
		st, serr := getIPEMonitoringState(oc)
		if serr != nil {
			e2e.Logf("%v", serr)
			return false, nil
		}
		e2e.Logf("IPE monitoring resources: servicemonitor=%v prometheusrule=%v metricsPort=%q (wantPresent=%v, wantRule=%v)", st.ServiceMonitor, st.PrometheusRule, st.MetricsPort, wantPresent, wantRule)
		if wantPresent {
			return st.ServiceMonitor && st.PrometheusRule == wantRule && st.MetricsPort == ipeMetricsPort, nil
		}
		return !st.ServiceMonitor && !st.PrometheusRule && st.MetricsPort == "", nil
	})
	if wantPresent {
		compat_otp.AssertWaitPollNoErr(err, fmt.Sprintf("IPE ServiceMonitor and metal3-state metrics port 9608 were not created, or PrometheusRule presence is not %v", wantRule))
		return
	}
	compat_otp.AssertWaitPollNoErr(err, "IPE ServiceMonitor, PrometheusRule, or metal3-state metrics port were not removed")
}

func waitForMetal3DefaultAlertRules(oc *exutil.CLI) {
	// BaremetalStaleMetrics must hold for 5m before it fires.
	const staleForSeconds = 300
	requiredAlerts := []string{
		"BaremetalTemperatureHealth",
		"BaremetalPowerHealth",
		"BaremetalFanHealth",
		"BaremetalDriveHealth",
		"BaremetalStaleMetrics",
	}

	err := wait.PollUntilContextTimeout(context.Background(), 10*time.Second, 3*time.Minute, true, func(context.Context) (bool, error) {
		resp, rerr := getPrometheusAlertRules(oc)
		if rerr != nil {
			e2e.Logf("Failed to get prometheus alert rules: %v", rerr)
			return false, nil
		}

		foundHealth := false
		foundMonitoring := false
		foundAlerts := map[string]string{}
		staleFor := 0.0
		for _, group := range resp.Data.Groups {
			if !strings.Contains(group.File, ipePrometheusRuleName) {
				continue
			}
			if group.Name == "baremetal.health" {
				foundHealth = true
			}
			if group.Name == "baremetal.monitoring" {
				foundMonitoring = true
			}
			for _, rule := range group.Rules {
				foundAlerts[rule.Name] = rule.Query
				if rule.Name == "BaremetalStaleMetrics" {
					staleFor = rule.Duration
				}
			}
		}

		if !foundHealth || !foundMonitoring {
			e2e.Logf("metal3-defaults groups not loaded yet health=%v monitoring=%v", foundHealth, foundMonitoring)
			return false, nil
		}
		for _, name := range requiredAlerts {
			if _, ok := foundAlerts[name]; !ok {
				e2e.Logf("alert %s not loaded from metal3-defaults yet", name)
				return false, nil
			}
		}
		if !strings.Contains(foundAlerts["BaremetalStaleMetrics"], "baremetal_last_payload_timestamp_seconds") || !staleThresholdRe.MatchString(foundAlerts["BaremetalStaleMetrics"]) {
			e2e.Logf("BaremetalStaleMetrics expr not as expected: %s", foundAlerts["BaremetalStaleMetrics"])
			return false, nil
		}
		if staleFor != staleForSeconds {
			e2e.Logf("BaremetalStaleMetrics duration is %vs, want %ds", staleFor, staleForSeconds)
			return false, nil
		}

		e2e.Logf("Loaded metal3-defaults alert groups health=%v monitoring=%v alerts=%v", foundHealth, foundMonitoring, foundAlerts)
		return true, nil
	})
	compat_otp.AssertWaitPollNoErr(err, "CMO Prometheus did not load metal3-defaults baremetal.health/baremetal.monitoring alert groups")
}

// ipeNodeNameMatchesBMH reports whether an IPE node_name label refers to the
// given BMH. BMO names Ironic nodes "<namespace>~<bmh name>".
func ipeNodeNameMatchesBMH(nodeName, bmh string) bool {
	return nodeName == bmh || strings.HasSuffix(nodeName, "~"+bmh)
}

// metal3PodStartTime returns when the metal3 pod started, by the cluster
// clock (the clock IPE payload timestamps also come from).
func metal3PodStartTime(oc *exutil.CLI, pod string) time.Time {
	out, err := ocStdout(oc.AsAdmin().Run("get").Args("pod", pod, "-n", machineAPINamespace, "-o=jsonpath={.status.startTime}"))
	o.Expect(err).NotTo(o.HaveOccurred(), "failed to get start time of pod %s", pod)
	t, err := time.Parse(time.RFC3339, strings.TrimSpace(out))
	o.Expect(err).NotTo(o.HaveOccurred(), "unexpected start time %q for pod %s", out, pod)
	return t
}

// waitForIPESeriesForHosts waits until platform Prometheus has a
// baremetal_last_payload_timestamp_seconds series for every given BMH
// whose payload is newer than since. The metal3 pod's /shared is an
// emptyDir, so a payload older than the pod comes from a previous pod: an
// instant query keeps returning such a series for up to 5 minutes.
func waitForIPESeriesForHosts(oc *exutil.CLI, hosts []bmhInfo, since time.Time, timeout time.Duration) {
	query := fmt.Sprintf(`%s{job="metal3-state"} > %d`, ipeHardwarePayloadMetric, since.Unix())
	err := wait.PollUntilContextTimeout(context.Background(), 15*time.Second, timeout, true, func(context.Context) (bool, error) {
		series, qerr := queryPrometheusSeriesLabels(oc, query)
		if qerr != nil {
			e2e.Logf("%v", qerr)
			return false, nil
		}
		var missing []string
		for _, h := range hosts {
			found := false
			for _, s := range series {
				if ipeNodeNameMatchesBMH(s["node_name"], h.Name) {
					found = true
					break
				}
			}
			if !found {
				missing = append(missing, h.Name)
			}
		}
		if len(missing) > 0 {
			e2e.Logf("No %s series newer than %s yet for BMHs %v", ipeHardwarePayloadMetric, since.UTC().Format(time.RFC3339), missing)
			return false, nil
		}
		return true, nil
	})
	compat_otp.AssertWaitPollNoErr(err, fmt.Sprintf("CMO did not scrape %s for every Redfish BMH", ipeHardwarePayloadMetric))
}

func readPrometheusExporterField(oc *exutil.CLI, field string) (string, error) {
	val, err := ocStdout(oc.AsAdmin().Run("get").Args("provisioning", "provisioning-configuration", fmt.Sprintf("-o=jsonpath={.spec.prometheusExporter.%s}", field)))
	if err != nil {
		return "", fmt.Errorf("failed to read spec.prometheusExporter.%s: %w", field, err)
	}
	return val, nil
}

func getPrometheusExporterField(oc *exutil.CLI, field string) string {
	val, err := readPrometheusExporterField(oc, field)
	o.Expect(err).NotTo(o.HaveOccurred())
	return val
}

// patchPrometheusExporterField merge-patches spec.prometheusExporter.<field>
// with a raw JSON value and returns the CLI output and error so callers can
// assert on API validation rejections.
func patchPrometheusExporterField(oc *exutil.CLI, field, rawJSONValue string) (string, error) {
	patch := fmt.Sprintf(`{"spec":{"prometheusExporter":{%q:%s}}}`, field, rawJSONValue)
	return oc.AsAdmin().Run("patch").Args("provisioning", "provisioning-configuration", "--type=merge", "-p", patch).Output()
}

// restorePrometheusExporterField puts a field back to its original value, or
// removes it (letting the CRD default apply) if it was unset.
// The original value must be a JSON literal (number or bool) as returned by
// getPrometheusExporterField.
func restorePrometheusExporterField(oc *exutil.CLI, field, original string) {
	value := "null"
	if original != "" {
		value = original
	}
	_, err := patchPrometheusExporterField(oc, field, value)
	o.Expect(err).NotTo(o.HaveOccurred(), "failed to restore spec.prometheusExporter.%s", field)
}

func metal3IronicEnv(oc *exutil.CLI, pod, name string) string {
	// printenv exits 1 for an unset variable; "|| true" turns that into an
	// empty value so the caller's assertion reports it.
	out, err := execInMetal3Ironic(oc, pod, "printenv "+name+" || true")
	o.Expect(err).NotTo(o.HaveOccurred(), "failed to read %s from metal3-ironic", name)
	return strings.TrimSpace(out)
}

// waitForIPEPrometheusRuleState waits for the metal3-defaults PrometheusRule
// to be present or absent while the ServiceMonitor and metrics port stay.
func waitForIPEPrometheusRuleState(oc *exutil.CLI, wantRule bool) {
	err := wait.PollUntilContextTimeout(context.Background(), 5*time.Second, 180*time.Second, true, func(context.Context) (bool, error) {
		st, serr := getIPEMonitoringState(oc)
		if serr != nil {
			e2e.Logf("%v", serr)
			return false, nil
		}
		e2e.Logf("servicemonitor=%v prometheusrule=%v metricsPort=%q (wantRule=%v)", st.ServiceMonitor, st.PrometheusRule, st.MetricsPort, wantRule)
		if !st.ServiceMonitor || st.MetricsPort != ipeMetricsPort {
			return false, fmt.Errorf("ServiceMonitor or metrics port removed while only default rules were toggled (servicemonitor=%v port=%q)", st.ServiceMonitor, st.MetricsPort)
		}
		return st.PrometheusRule == wantRule, nil
	})
	compat_otp.AssertWaitPollNoErr(err, fmt.Sprintf("PrometheusRule %s presence did not become %v", ipePrometheusRuleName, wantRule))
}

// waitForMetal3DefaultRulesUnloaded waits until CMO Prometheus no longer
// serves any rule group from the metal3-defaults PrometheusRule.
func waitForMetal3DefaultRulesUnloaded(oc *exutil.CLI) {
	err := wait.PollUntilContextTimeout(context.Background(), 10*time.Second, 5*time.Minute, true, func(context.Context) (bool, error) {
		resp, rerr := getPrometheusAlertRules(oc)
		if rerr != nil {
			e2e.Logf("Failed to get prometheus alert rules: %v", rerr)
			return false, nil
		}
		for _, group := range resp.Data.Groups {
			if strings.Contains(group.File, ipePrometheusRuleName) {
				e2e.Logf("Prometheus still serves group %s from %s", group.Name, group.File)
				return false, nil
			}
		}
		return true, nil
	})
	compat_otp.AssertWaitPollNoErr(err, "CMO Prometheus still serves metal3-defaults rule groups after disableDefaultPrometheusRules=true")
}

// setBMHDetached adds or removes the detached annotation. Removing an
// absent annotation succeeds, so this can run both in the test body and in
// deferred cleanup.
func setBMHDetached(oc *exutil.CLI, bmh string, detached bool) {
	arg := "baremetalhost.metal3.io/detached="
	if !detached {
		arg = "baremetalhost.metal3.io/detached-"
	}
	out, err := oc.AsAdmin().Run("annotate").Args("bmh", bmh, "-n", machineAPINamespace, arg, "--overwrite").Output()
	o.Expect(err).NotTo(o.HaveOccurred(), "failed to set detached=%v on BMH %s: %s", detached, bmh, out)
}

// staleAlertNodes returns the node_name labels of BaremetalStaleMetrics
// alerts whose alertstate matches the regex states ("firing",
// "firing|pending").
func staleAlertNodes(oc *exutil.CLI, states string) ([]string, error) {
	series, err := queryPrometheusSeriesLabels(oc, `ALERTS{alertname="BaremetalStaleMetrics",alertstate=~"`+states+`"}`)
	if err != nil {
		return nil, err
	}
	nodes := make([]string, 0, len(series))
	for _, s := range series {
		nodes = append(nodes, s["node_name"])
	}
	return nodes, nil
}

// staleAlertNodesWithRetry is staleAlertNodes retried for 2 minutes, for
// one-off reads where a transient Prometheus exec failure must not fail
// the spec.
func staleAlertNodesWithRetry(oc *exutil.CLI, states string) []string {
	var nodes []string
	err := wait.PollUntilContextTimeout(context.Background(), 5*time.Second, 2*time.Minute, true, func(context.Context) (bool, error) {
		n, qerr := staleAlertNodes(oc, states)
		if qerr != nil {
			e2e.Logf("%v", qerr)
			return false, nil
		}
		nodes = n
		return true, nil
	})
	compat_otp.AssertWaitPollNoErr(err, "Failed to query BaremetalStaleMetrics alerts")
	return nodes
}
