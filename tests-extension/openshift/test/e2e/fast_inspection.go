package baremetal

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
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
	fastInspectionMode           = "fast"
	fastInspectionAnnotation     = "inspect.metal3.io"
	fastInspectionCommandTimeout = 2 * time.Minute
	fastInspectionDeleteTimeout  = 20 * time.Minute
)

type fastInspectionBMHList struct {
	Items []fastInspectionBMH `json:"items"`
}

type fastInspectionBMH struct {
	Metadata struct {
		Name        string            `json:"name"`
		Annotations map[string]string `json:"annotations"`
	} `json:"metadata"`
	Spec struct {
		Online bool `json:"online"`
		BMC    struct {
			Address                        string `json:"address"`
			CredentialsName                string `json:"credentialsName"`
			DisableCertificateVerification bool   `json:"disableCertificateVerification"`
		} `json:"bmc"`
		BootMACAddress string `json:"bootMACAddress"`
		ConsumerRef    *struct {
			Name string `json:"name"`
		} `json:"consumerRef"`
		InspectionMode string `json:"inspectionMode"`
	} `json:"spec"`
	Status struct {
		ErrorMessage string                  `json:"errorMessage"`
		Hardware     *fastInspectionHardware `json:"hardware"`
		Provisioning struct {
			State string `json:"state"`
		} `json:"provisioning"`
		OperationHistory struct {
			Inspect fastInspectionOperation `json:"inspect"`
		} `json:"operationHistory"`
	} `json:"status"`
}

type fastInspectionHardwareData struct {
	Spec struct {
		Hardware *fastInspectionHardware `json:"hardware"`
	} `json:"spec"`
}

type fastInspectionHardware struct {
	CPU struct {
		Arch  string `json:"arch"`
		Model string `json:"model"`
		Count int    `json:"count"`
	} `json:"cpu"`
	RAMMebibytes int `json:"ramMebibytes"`
	NIC          []struct {
		Name       string `json:"name"`
		Model      string `json:"model"`
		MAC        string `json:"mac"`
		IP         string `json:"ip"`
		SpeedGbps  int    `json:"speedGbps"`
		PCIAddress string `json:"pciAddress"`
	} `json:"nics"`
	Storage []struct {
		Name         string `json:"name"`
		SizeBytes    int64  `json:"sizeBytes"`
		Vendor       string `json:"vendor"`
		Model        string `json:"model"`
		SerialNumber string `json:"serialNumber"`
	} `json:"storage"`
	SystemVendor struct {
		Manufacturer string `json:"manufacturer"`
		ProductName  string `json:"productName"`
		SerialNumber string `json:"serialNumber"`
	} `json:"systemVendor"`
	Firmware struct {
		BIOS struct {
			Date    string `json:"date"`
			Vendor  string `json:"vendor"`
			Version string `json:"version"`
		} `json:"bios"`
	} `json:"firmware"`
	Hostname string `json:"hostname"`
}

type fastInspectionOperation struct {
	Start time.Time `json:"start"`
	End   time.Time `json:"end"`
}

// runFastInspectionCommand runs an oc command with a cancellation context.
// CLI.Output uses exec.Cmd.Wait without a context, so using it directly from
// a polling callback can outlive the poller's deadline if oc hangs.
func runFastInspectionCommand(ctx context.Context, command *exutil.CLI) (string, error) {
	cmd, stdout, stderr, err := command.Background()
	if err != nil {
		return "", err
	}

	waitErr := make(chan error, 1)
	go func() {
		waitErr <- cmd.Wait()
	}()

	select {
	case err := <-waitErr:
		output := strings.TrimSpace(stdout.String() + "\n" + stderr.String())
		return output, err
	case <-ctx.Done():
		killErr := cmd.Process.Kill()
		waitResult := <-waitErr
		if killErr != nil && !errors.Is(killErr, os.ErrProcessDone) {
			return "", fmt.Errorf("%w; killing timed-out oc process: %v (wait result: %v)", ctx.Err(), killErr, waitResult)
		}
		return "", ctx.Err()
	}
}

func runFastInspectionCommandWithTimeout(command *exutil.CLI) (string, error) {
	return runFastInspectionCommandWithDuration(command, fastInspectionCommandTimeout)
}

func runFastInspectionCommandWithDuration(command *exutil.CLI, timeout time.Duration) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	return runFastInspectionCommand(ctx, command)
}

func getFastInspectionBMHs(oc *exutil.CLI) fastInspectionBMHList {
	raw, err := runFastInspectionCommandWithTimeout(oc.AsAdmin().WithoutNamespace().Run("get").Args(
		"baremetalhosts", "-n", machineAPINamespace, "-o=json",
	))
	o.Expect(err).NotTo(o.HaveOccurred(), "failed to list BareMetalHosts")

	var hosts fastInspectionBMHList
	o.Expect(json.Unmarshal([]byte(raw), &hosts)).NotTo(o.HaveOccurred(), "failed to decode BareMetalHosts")
	return hosts
}

func fetchFastInspectionBMH(ctx context.Context, oc *exutil.CLI, name string) (fastInspectionBMH, error) {
	raw, err := runFastInspectionCommand(ctx, oc.AsAdmin().WithoutNamespace().Run("get").Args(
		"baremetalhost", name, "-n", machineAPINamespace, "-o=json",
	))
	if err != nil {
		return fastInspectionBMH{}, err
	}

	var host fastInspectionBMH
	if err := json.Unmarshal([]byte(raw), &host); err != nil {
		return fastInspectionBMH{}, fmt.Errorf("decoding BareMetalHost %s: %w", name, err)
	}
	return host, nil
}

func getFastInspectionBMH(oc *exutil.CLI, name string) fastInspectionBMH {
	ctx, cancel := context.WithTimeout(context.Background(), fastInspectionCommandTimeout)
	defer cancel()
	host, err := fetchFastInspectionBMH(ctx, oc, name)
	o.Expect(err).NotTo(o.HaveOccurred(), "failed to get BareMetalHost %s", name)
	return host
}

func getFastInspectionHardwareData(oc *exutil.CLI, name string) (fastInspectionHardwareData, error) {
	raw, err := runFastInspectionCommandWithTimeout(oc.AsAdmin().WithoutNamespace().Run("get").Args(
		"hardwaredata", name, "-n", machineAPINamespace, "-o=json",
	))
	if err != nil {
		return fastInspectionHardwareData{}, err
	}

	var data fastInspectionHardwareData
	if err := json.Unmarshal([]byte(raw), &data); err != nil {
		return fastInspectionHardwareData{}, fmt.Errorf("decoding HardwareData %s: %w", name, err)
	}
	return data, nil
}

func bmcDriver(address string) string {
	driver, _, _ := strings.Cut(address, "://")
	return strings.ToLower(driver)
}

func supportsFastInspection(address string) bool {
	driver := bmcDriver(address)
	return strings.HasPrefix(driver, "redfish") ||
		strings.HasPrefix(driver, "idrac") ||
		strings.HasPrefix(driver, "ilo5")
}

func fastInspectionReenrollmentEligible(host fastInspectionBMH) bool {
	return host.Status.Provisioning.State == "available" &&
		host.Spec.ConsumerRef == nil &&
		host.Metadata.Annotations[fastInspectionAnnotation] != "disabled" &&
		supportsFastInspection(host.Spec.BMC.Address)
}

func patchFastInspectionBMHDryRun(oc *exutil.CLI, name, patch string) (string, error) {
	return runFastInspectionCommandWithTimeout(oc.AsAdmin().WithoutNamespace().Run("patch").Args(
		"baremetalhost", name, "-n", machineAPINamespace,
		"--type=merge", "-p", patch, "--dry-run=server",
	))
}

func createFastInspectionIPMIDryRun(oc *exutil.CLI, source fastInspectionBMH) (string, error) {
	bootMAC := source.Spec.BootMACAddress
	if bootMAC == "" {
		bootMAC = "02:00:00:00:00:01"
	}
	manifest := map[string]any{
		"apiVersion": "metal3.io/v1alpha1",
		"kind":       "BareMetalHost",
		"metadata": map[string]any{
			"name":      fmt.Sprintf("fast-inspection-ipmi-dry-run-%d", time.Now().UnixNano()),
			"namespace": machineAPINamespace,
		},
		"spec": map[string]any{
			"online": false,
			"bmc": map[string]any{
				"address":                        "ipmi://192.0.2.1",
				"credentialsName":                source.Spec.BMC.CredentialsName,
				"disableCertificateVerification": source.Spec.BMC.DisableCertificateVerification,
			},
			"bootMACAddress": bootMAC,
			"inspectionMode": fastInspectionMode,
		},
	}
	raw, err := json.Marshal(manifest)
	if err != nil {
		return "", err
	}
	return runFastInspectionCommandWithTimeout(oc.AsAdmin().WithoutNamespace().Run("create").Args(
		"-f", "-", "--dry-run=server",
	).InputString(string(raw)))
}

func getFastInspectionBMHDocument(oc *exutil.CLI, name string) (map[string]any, error) {
	raw, err := runFastInspectionCommandWithTimeout(oc.AsAdmin().WithoutNamespace().Run("get").Args(
		"baremetalhost", name, "-n", machineAPINamespace, "-o=json",
	))
	if err != nil {
		return nil, err
	}
	var document map[string]any
	if err := json.Unmarshal([]byte(raw), &document); err != nil {
		return nil, fmt.Errorf("decoding BareMetalHost %s: %w", name, err)
	}
	return document, nil
}

func prepareFastInspectionBMHDocument(document map[string]any, mode string) (map[string]any, error) {
	raw, err := json.Marshal(document)
	if err != nil {
		return nil, err
	}
	var prepared map[string]any
	if err := json.Unmarshal(raw, &prepared); err != nil {
		return nil, err
	}
	metadata, ok := prepared["metadata"].(map[string]any)
	if !ok {
		return nil, fmt.Errorf("BareMetalHost document has no metadata")
	}
	for _, field := range []string{"resourceVersion", "uid", "creationTimestamp", "generation", "managedFields"} {
		delete(metadata, field)
	}
	delete(prepared, "status")
	spec, ok := prepared["spec"].(map[string]any)
	if !ok {
		return nil, fmt.Errorf("BareMetalHost document has no spec")
	}
	if mode == fastInspectionMode {
		if annotations, ok := metadata["annotations"].(map[string]any); ok {
			delete(annotations, fastInspectionAnnotation)
		}
		spec["inspectionMode"] = fastInspectionMode
	}
	return prepared, nil
}

func createFastInspectionBMHDocument(oc *exutil.CLI, document map[string]any) error {
	raw, err := json.Marshal(document)
	if err != nil {
		return err
	}
	_, err = runFastInspectionCommandWithTimeout(oc.AsAdmin().WithoutNamespace().Run("create").Args(
		"-f", "-",
	).InputString(string(raw)))
	return err
}

func waitForFastInspectionBMHDeleted(oc *exutil.CLI, name string) error {
	err := wait.PollUntilContextTimeout(context.Background(), 2*time.Second, fastInspectionDeleteTimeout, true, func(ctx context.Context) (bool, error) {
		output, err := runFastInspectionCommand(ctx, oc.AsAdmin().WithoutNamespace().Run("get").Args(
			"baremetalhost", name, "-n", machineAPINamespace, "-o=name",
		))
		if err != nil && strings.Contains(strings.ToLower(output), "not found") {
			return true, nil
		}
		return false, nil
	})
	return err
}

func waitForFastInspectionBMHAvailable(oc *exutil.CLI, name string) error {
	err := wait.PollUntilContextTimeout(context.Background(), 2*time.Second, 20*time.Minute, true, func(ctx context.Context) (bool, error) {
		host, err := fetchFastInspectionBMH(ctx, oc, name)
		if err != nil {
			return false, nil
		}
		if host.Status.Provisioning.State != "available" {
			return false, nil
		}
		return true, nil
	})
	if err != nil {
		return fmt.Errorf("BareMetalHost %s did not become available: %w", name, err)
	}
	return nil
}

func restoreFastInspectionBMHDocument(oc *exutil.CLI, name string, document map[string]any) error {
	// Remove a possibly partial object before restoring the original snapshot.
	deleteOutput, deleteErr := runFastInspectionCommandWithDuration(oc.AsAdmin().WithoutNamespace().Run("delete").Args(
		"baremetalhost", name, "-n", machineAPINamespace, "--wait=true",
	), fastInspectionDeleteTimeout)
	if err := waitForFastInspectionBMHDeleted(oc, name); err != nil {
		if deleteErr != nil {
			return fmt.Errorf("deleting BareMetalHost %s: %v; waiting for deletion: %w", name, deleteErr, err)
		}
		return fmt.Errorf("waiting for BareMetalHost %s deletion: %w", name, err)
	}
	if deleteErr != nil && !strings.Contains(strings.ToLower(deleteOutput), "not found") {
		e2e.Logf("Delete of BareMetalHost %s returned an error, but deletion completed: %v", name, deleteErr)
	}
	if err := createFastInspectionBMHDocument(oc, document); err != nil {
		return err
	}
	return waitForFastInspectionBMHAvailable(oc, name)
}

func recreateFastInspectionBMH(oc *exutil.CLI, name string) (func() error, error) {
	original, err := getFastInspectionBMHDocument(oc, name)
	if err != nil {
		return nil, fmt.Errorf("saving BareMetalHost %s: %w", name, err)
	}
	prepared, err := prepareFastInspectionBMHDocument(original, fastInspectionMode)
	if err != nil {
		return nil, fmt.Errorf("preparing BareMetalHost %s: %w", name, err)
	}
	restore, err := prepareFastInspectionBMHDocument(original, "")
	if err != nil {
		return nil, fmt.Errorf("preparing BareMetalHost %s for restoration: %w", name, err)
	}

	if _, err := runFastInspectionCommandWithDuration(oc.AsAdmin().WithoutNamespace().Run("delete").Args(
		"baremetalhost", name, "-n", machineAPINamespace, "--wait=true",
	), fastInspectionDeleteTimeout); err != nil {
		restoreErr := restoreFastInspectionBMHDocument(oc, name, restore)
		if restoreErr == nil {
			return nil, fmt.Errorf("deleting BareMetalHost %s: %v (original restored)", name, err)
		}
		return nil, fmt.Errorf("deleting BareMetalHost %s: %w; restoring original: %v", name, err, restoreErr)
	}
	if err := createFastInspectionBMHDocument(oc, prepared); err != nil {
		restoreErr := restoreFastInspectionBMHDocument(oc, name, restore)
		if restoreErr != nil {
			return nil, fmt.Errorf("recreating BareMetalHost %s with fast inspection: %v; restoring original: %w", name, err, restoreErr)
		}
		return nil, fmt.Errorf("recreating BareMetalHost %s with fast inspection: %w (original restored)", name, err)
	}
	return func() error {
		return restoreFastInspectionBMHDocument(oc, name, restore)
	}, nil
}

func waitForFastInspectionState(oc *exutil.CLI, name, wanted string, timeout time.Duration) fastInspectionBMH {
	var current fastInspectionBMH
	err := wait.PollUntilContextTimeout(context.Background(), 2*time.Second, timeout, true, func(ctx context.Context) (bool, error) {
		snapshot, err := fetchFastInspectionBMH(ctx, oc, name)
		if err != nil {
			e2e.Logf("Transient error getting BareMetalHost %s: %v", name, err)
			return false, nil
		}
		current = snapshot
		if current.Status.Provisioning.State != wanted {
			e2e.Logf("BareMetalHost %s state is %q, waiting for %q", name, current.Status.Provisioning.State, wanted)
			return false, nil
		}
		return true, nil
	})
	o.Expect(err).NotTo(o.HaveOccurred(), "BareMetalHost %s did not reach %s", name, wanted)
	return current
}

func waitForInitialFastInspection(oc *exutil.CLI, name string) {
	var state string
	err := wait.PollUntilContextTimeout(context.Background(), 2*time.Second, 20*time.Minute, true, func(ctx context.Context) (bool, error) {
		host, err := fetchFastInspectionBMH(ctx, oc, name)
		if err != nil {
			e2e.Logf("Transient error getting BareMetalHost %s: %v", name, err)
			return false, nil
		}
		state = host.Status.Provisioning.State
		switch state {
		case "inspecting":
			e2e.Logf("Observed BareMetalHost %s in inspecting", name)
			return true, nil
		case "available":
			if !host.Status.OperationHistory.Inspect.Start.IsZero() && !host.Status.OperationHistory.Inspect.End.IsZero() {
				e2e.Logf("BareMetalHost %s completed inspecting before the test began polling", name)
				return true, nil
			}
		}
		e2e.Logf("BareMetalHost %s state is %q, waiting for inspecting", name, state)
		return false, nil
	})
	o.Expect(err).NotTo(o.HaveOccurred(), "BareMetalHost %s did not pass through inspecting", name)
}

func waitForFastInspectionReinspect(oc *exutil.CLI, name string, previousEnd time.Time) fastInspectionBMH {
	var current fastInspectionBMH
	err := wait.PollUntilContextTimeout(context.Background(), 2*time.Second, 20*time.Minute, true, func(ctx context.Context) (bool, error) {
		snapshot, err := fetchFastInspectionBMH(ctx, oc, name)
		if err != nil {
			e2e.Logf("Transient error getting BareMetalHost %s: %v", name, err)
			return false, nil
		}
		current = snapshot
		start := snapshot.Status.OperationHistory.Inspect.Start
		end := snapshot.Status.OperationHistory.Inspect.End
		_, annotationPresent := snapshot.Metadata.Annotations[fastInspectionAnnotation]
		if snapshot.Status.Provisioning.State == "available" && !annotationPresent && !start.IsZero() && !end.IsZero() && !start.Before(previousEnd) {
			e2e.Logf("BareMetalHost %s re-inspection finished; start %s is not before previous end %s", name, start, previousEnd)
			return true, nil
		}
		e2e.Logf("BareMetalHost %s state is %q, inspection start %s, annotation present=%t, waiting for re-inspection to finish", name, snapshot.Status.Provisioning.State, start, annotationPresent)
		return false, nil
	})
	o.Expect(err).NotTo(o.HaveOccurred(), "BareMetalHost %s did not finish re-inspection", name)
	return current
}

func assertFastInspectionInventory(name string, data fastInspectionHardwareData) {
	o.Expect(data.Spec.Hardware).NotTo(o.BeNil(), "HardwareData %s has no hardware", name)
	hardware := data.Spec.Hardware
	o.Expect(hardware.CPU.Count).To(o.BeNumerically(">", 0), "HardwareData %s has no CPU count", name)
	o.Expect(hardware.RAMMebibytes).To(o.BeNumerically(">", 0), "HardwareData %s has no memory", name)
	o.Expect(hardware.NIC).NotTo(o.BeEmpty(), "HardwareData %s has no NICs", name)
	for _, nic := range hardware.NIC {
		o.Expect(nic.MAC).NotTo(o.BeEmpty(), "HardwareData %s has a NIC without a MAC address", name)
	}
	o.Expect(hardware.Storage).NotTo(o.BeEmpty(), "HardwareData %s has no storage devices", name)
	hasSizedStorage := false
	for _, disk := range hardware.Storage {
		if disk.SizeBytes > 0 {
			hasSizedStorage = true
			break
		}
	}
	o.Expect(hasSizedStorage).To(o.BeTrue(), "HardwareData %s has no storage device with a positive size", name)

	if hardware.CPU.Arch != "" || hardware.CPU.Model != "" {
		e2e.Logf("Fast inspection CPU: architecture=%q model=%q count=%d", hardware.CPU.Arch, hardware.CPU.Model, hardware.CPU.Count)
	}
	for _, nic := range hardware.NIC {
		if nic.MAC != "" || nic.Model != "" || nic.PCIAddress != "" || nic.SpeedGbps != 0 {
			e2e.Logf("Fast inspection NIC: name=%q mac=%q model=%q speedGbps=%d pciAddress=%q", nic.Name, maskMAC(nic.MAC), nic.Model, nic.SpeedGbps, nic.PCIAddress)
		}
	}
	for _, disk := range hardware.Storage {
		if disk.SizeBytes != 0 {
			e2e.Logf("Fast inspection disk: name=%q sizeBytes=%d vendor=%q model=%q", disk.Name, disk.SizeBytes, disk.Vendor, disk.Model)
		}
	}
	if hardware.SystemVendor.Manufacturer != "" || hardware.SystemVendor.ProductName != "" {
		e2e.Logf("Fast inspection system vendor: manufacturer=%q productName=%q", hardware.SystemVendor.Manufacturer, hardware.SystemVendor.ProductName)
	}
	if hardware.Firmware.BIOS.Vendor != "" || hardware.Firmware.BIOS.Version != "" || hardware.Firmware.BIOS.Date != "" {
		e2e.Logf("Fast inspection BIOS: vendor=%q version=%q date=%q", hardware.Firmware.BIOS.Vendor, hardware.Firmware.BIOS.Version, hardware.Firmware.BIOS.Date)
	}
}

func assertFastInspectionDidNotBoot(name string, host fastInspectionBMH, data fastInspectionHardwareData) {
	o.Expect(host.Status.Hardware).NotTo(o.BeNil(), "BareMetalHost %s has no hardware status", name)
	o.Expect(host.Status.Hardware.Hostname).To(o.BeEmpty(), "fast inspection must not populate the BMH hostname")
	for _, nic := range host.Status.Hardware.NIC {
		o.Expect(nic.IP).To(o.BeEmpty(), "fast inspection must not populate BMH NIC IPs")
	}

	o.Expect(data.Spec.Hardware).NotTo(o.BeNil(), "HardwareData %s has no hardware", name)
	o.Expect(data.Spec.Hardware.Hostname).To(o.BeEmpty(), "fast inspection must not populate the HardwareData hostname")
	for _, nic := range data.Spec.Hardware.NIC {
		o.Expect(nic.IP).To(o.BeEmpty(), "fast inspection must not populate HardwareData NIC IPs")
	}
}

var _ = g.Describe("[OTP][sig-baremetal] IPI BareMetal", func() {
	defer g.GinkgoRecover()
	var oc = compat_otp.NewCLI("fast-inspection", compat_otp.KubeConfigPath())

	g.BeforeEach(func() {
		skipIfNotBaremetal(oc)
	})

	// author: snaoum@redhat.com
	g.It("Author:snaoum-High-METAL-1784-Validate fast inspection API and agent inspection regression [Level0]", func() {
		hosts := getFastInspectionBMHs(oc)
		var supported *fastInspectionBMH
		for i := range hosts.Items {
			if supportsFastInspection(hosts.Items[i].Spec.BMC.Address) &&
				hosts.Items[i].Metadata.Annotations[fastInspectionAnnotation] != "disabled" {
				supported = &hosts.Items[i]
				break
			}
		}
		if supported == nil {
			g.Skip("No Redfish, iDRAC, or iLO5 BareMetalHost found")
		}
		o.Expect(supported.Spec.BMC.CredentialsName).NotTo(o.BeEmpty(), "BareMetalHost %s has no BMC credentialsName", supported.Metadata.Name)

		g.By("Accepting inspectionMode fast on a Redfish, iDRAC, or iLO5 host")
		_, err := patchFastInspectionBMHDryRun(oc, supported.Metadata.Name, `{"spec":{"inspectionMode":"fast"}}`)
		o.Expect(err).NotTo(o.HaveOccurred())

		g.By("Rejecting an invalid inspectionMode")
		output, err := patchFastInspectionBMHDryRun(oc, supported.Metadata.Name, `{"spec":{"inspectionMode":"banana"}}`)
		o.Expect(err).To(o.HaveOccurred())
		o.Expect(output).To(o.ContainSubstring("Unsupported value"))

		g.By("Rejecting contradictory fast mode and disabled inspection annotation")
		output, err = patchFastInspectionBMHDryRun(oc, supported.Metadata.Name, `{"metadata":{"annotations":{"inspect.metal3.io":"disabled"}},"spec":{"inspectionMode":"fast"}}`)
		o.Expect(err).To(o.HaveOccurred())
		o.Expect(output).To(o.ContainSubstring("inspect.metal3.io annotation and inspectionMode field have contradicting values"))

		g.By("Rejecting fast inspection on an IPMI host")
		output, err = createFastInspectionIPMIDryRun(oc, *supported)
		o.Expect(err).To(o.HaveOccurred())
		o.Expect(output).To(o.ContainSubstring("BMC driver ipmi does not support fast (out-of-band) inspection"))

		g.By("Checking that an already-provisioned agent-inspected host still has HardwareData")
		agentHostName := os.Getenv("FAST_INSPECTION_AGENT_BMH")
		var agentHost *fastInspectionBMH
		for i := range hosts.Items {
			if hosts.Items[i].Metadata.Name == agentHostName {
				agentHost = &hosts.Items[i]
				break
			}
		}
		if agentHost == nil && agentHostName == "" {
			for i := range hosts.Items {
				if hosts.Items[i].Status.Provisioning.State == "provisioned" &&
					(hosts.Items[i].Spec.InspectionMode == "" || hosts.Items[i].Spec.InspectionMode == "agent") {
					agentHost = &hosts.Items[i]
					agentHostName = hosts.Items[i].Metadata.Name
					break
				}
			}
		}
		o.Expect(agentHost).NotTo(o.BeNil(), "FAST_INSPECTION_AGENT_BMH %s was not found", agentHostName)
		o.Expect(agentHost.Status.Provisioning.State).To(o.Equal("provisioned"),
			"FAST_INSPECTION_AGENT_BMH %s must be provisioned", agentHostName)
		o.Expect(agentHost.Spec.InspectionMode).To(o.BeElementOf("", "agent"),
			"FAST_INSPECTION_AGENT_BMH %s must use agent inspection mode", agentHostName)
		data, err := getFastInspectionHardwareData(oc, agentHostName)
		o.Expect(err).NotTo(o.HaveOccurred(), "failed to read agent-produced HardwareData for %s", agentHostName)
		o.Expect(data.Spec.Hardware).NotTo(o.BeNil(), "agent-produced HardwareData %s has no hardware", agentHostName)
		e2e.Logf("Provisioned BareMetalHost %s is the explicit agent-inspection regression fixture", agentHostName)
	})

	// author: snaoum@redhat.com
	g.It("Author:snaoum-High-METAL-1784-Inspect and re-inspect a host using fast out-of-band inspection [Serial][Disruptive]", func() {
		hosts := getFastInspectionBMHs(oc)
		var candidate *fastInspectionBMH
		if selected := os.Getenv("FAST_INSPECTION_BMH"); selected != "" {
			for i := range hosts.Items {
				if hosts.Items[i].Metadata.Name == selected {
					candidate = &hosts.Items[i]
					break
				}
			}
			o.Expect(candidate).NotTo(o.BeNil(), "FAST_INSPECTION_BMH %s was not found", selected)
			o.Expect(fastInspectionReenrollmentEligible(*candidate)).To(o.BeTrue(),
				"FAST_INSPECTION_BMH %s must be available, unconsumed, not disabled, and use a Redfish, iDRAC, or iLO5 address", selected)
		} else {
			for i := range hosts.Items {
				if fastInspectionReenrollmentEligible(hosts.Items[i]) {
					candidate = &hosts.Items[i]
					break
				}
			}
			if candidate == nil {
				g.Skip("No available, unconsumed, non-disabled Redfish, iDRAC, or iLO5 BareMetalHost found")
			}
		}
		name := candidate.Metadata.Name
		e2e.Logf("Using BareMetalHost %s with BMC driver %s", name, bmcDriver(candidate.Spec.BMC.Address))

		g.By("Re-enrolling the unused host with fast inspection to exercise initial inspection")
		restoreBMH, err := recreateFastInspectionBMH(oc, name)
		o.Expect(err).NotTo(o.HaveOccurred())
		g.DeferCleanup(func() {
			o.Expect(restoreBMH()).NotTo(o.HaveOccurred(), "failed to restore BareMetalHost %s after fast inspection test", name)
		})

		g.By("Waiting for the initial fast inspection to pass through inspecting and reach available")
		waitForInitialFastInspection(oc, name)
		initial := waitForFastInspectionState(oc, name, "available", 20*time.Minute)
		o.Expect(initial.Status.ErrorMessage).To(o.BeEmpty())
		o.Expect(initial.Spec.InspectionMode).To(o.Equal(fastInspectionMode))
		o.Expect(initial.Status.OperationHistory.Inspect.Start.IsZero()).To(o.BeFalse(), "initial inspection has no start time")
		o.Expect(initial.Status.OperationHistory.Inspect.End.IsZero()).To(o.BeFalse(), "initial inspection has no end time")
		initialDuration := initial.Status.OperationHistory.Inspect.End.Sub(initial.Status.OperationHistory.Inspect.Start)
		e2e.Logf("Initial fast inspection of %s took %s", name, initialDuration)

		initialHardwareData, err := getFastInspectionHardwareData(oc, name)
		o.Expect(err).NotTo(o.HaveOccurred())
		assertFastInspectionInventory(name, initialHardwareData)
		assertFastInspectionDidNotBoot(name, initial, initialHardwareData)

		g.By("Deleting HardwareData and requesting re-inspection")
		_, err = runFastInspectionCommandWithTimeout(oc.AsAdmin().WithoutNamespace().Run("delete").Args(
			"hardwaredata", name, "-n", machineAPINamespace, "--wait=true",
		))
		o.Expect(err).NotTo(o.HaveOccurred())
		_, err = runFastInspectionCommandWithTimeout(oc.AsAdmin().WithoutNamespace().Run("annotate").Args(
			"baremetalhost", name, "-n", machineAPINamespace,
			fastInspectionAnnotation+"=", "--overwrite",
		))
		o.Expect(err).NotTo(o.HaveOccurred())

		g.By("Waiting for re-inspection to return to available")
		reinspected := waitForFastInspectionReinspect(oc, name, initial.Status.OperationHistory.Inspect.End)
		o.Expect(reinspected.Status.ErrorMessage).To(o.BeEmpty())
		o.Expect(reinspected.Spec.InspectionMode).To(o.Equal(fastInspectionMode))
		_, annotationPresent := reinspected.Metadata.Annotations[fastInspectionAnnotation]
		o.Expect(annotationPresent).To(o.BeFalse(), "inspection annotation was not removed")
		o.Expect(reinspected.Status.OperationHistory.Inspect.Start.Before(initial.Status.OperationHistory.Inspect.End)).To(o.BeFalse(),
			"re-inspection start %s is before initial inspection end %s",
			reinspected.Status.OperationHistory.Inspect.Start, initial.Status.OperationHistory.Inspect.End)
		o.Expect(reinspected.Status.OperationHistory.Inspect.End.IsZero()).To(o.BeFalse(), "re-inspection has no end time")
		e2e.Logf("Re-inspection of %s took %s", name,
			reinspected.Status.OperationHistory.Inspect.End.Sub(reinspected.Status.OperationHistory.Inspect.Start))

		reinspectedHardwareData, err := getFastInspectionHardwareData(oc, name)
		o.Expect(err).NotTo(o.HaveOccurred())
		assertFastInspectionInventory(name, reinspectedHardwareData)
		assertFastInspectionDidNotBoot(name, reinspected, reinspectedHardwareData)
	})
})
