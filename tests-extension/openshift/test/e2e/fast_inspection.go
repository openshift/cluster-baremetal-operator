package baremetal

import (
	"context"
	"encoding/json"
	"fmt"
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
	fastInspectionMode       = "fast"
	fastInspectionAnnotation = "inspect.metal3.io"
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
		BMC struct {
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

func getFastInspectionBMHs(oc *exutil.CLI) fastInspectionBMHList {
	raw, err := oc.AsAdmin().WithoutNamespace().Run("get").Args(
		"baremetalhosts", "-n", machineAPINamespace, "-o=json",
	).Output()
	o.Expect(err).NotTo(o.HaveOccurred(), "failed to list BareMetalHosts")

	var hosts fastInspectionBMHList
	o.Expect(json.Unmarshal([]byte(raw), &hosts)).NotTo(o.HaveOccurred(), "failed to decode BareMetalHosts")
	return hosts
}

func getFastInspectionBMH(oc *exutil.CLI, name string) fastInspectionBMH {
	raw, err := oc.AsAdmin().WithoutNamespace().Run("get").Args(
		"baremetalhost", name, "-n", machineAPINamespace, "-o=json",
	).Output()
	o.Expect(err).NotTo(o.HaveOccurred(), "failed to get BareMetalHost %s", name)

	var host fastInspectionBMH
	o.Expect(json.Unmarshal([]byte(raw), &host)).NotTo(o.HaveOccurred(), "failed to decode BareMetalHost %s", name)
	return host
}

func getFastInspectionHardwareData(oc *exutil.CLI, name string) (fastInspectionHardwareData, error) {
	raw, err := oc.AsAdmin().WithoutNamespace().Run("get").Args(
		"hardwaredata", name, "-n", machineAPINamespace, "-o=json",
	).Output()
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
	return strings.HasPrefix(driver, "redfish") || strings.HasPrefix(driver, "idrac")
}

func patchFastInspectionBMHDryRun(oc *exutil.CLI, name, patch string) (string, error) {
	return oc.AsAdmin().WithoutNamespace().Run("patch").Args(
		"baremetalhost", name, "-n", machineAPINamespace,
		"--type=merge", "-p", patch, "--dry-run=server",
	).Output()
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
	return oc.AsAdmin().WithoutNamespace().Run("create").Args(
		"-f", "-", "--dry-run=server",
	).InputString(string(raw)).Output()
}

func waitForFastInspectionState(oc *exutil.CLI, name, wanted string, timeout time.Duration) fastInspectionBMH {
	var current fastInspectionBMH
	err := wait.PollUntilContextTimeout(context.Background(), 2*time.Second, timeout, true, func(ctx context.Context) (bool, error) {
		raw, err := oc.AsAdmin().WithoutNamespace().Run("get").Args(
			"baremetalhost", name, "-n", machineAPINamespace, "-o=json",
		).Output()
		if err != nil {
			e2e.Logf("Transient error getting BareMetalHost %s: %v", name, err)
			return false, nil
		}
		if err := json.Unmarshal([]byte(raw), &current); err != nil {
			return false, err
		}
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
		host := getFastInspectionBMH(oc, name)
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

func assertFastInspectionInventory(name string, data fastInspectionHardwareData) {
	o.Expect(data.Spec.Hardware).NotTo(o.BeNil(), "HardwareData %s has no hardware", name)
	hardware := data.Spec.Hardware
	o.Expect(hardware.CPU.Count).To(o.BeNumerically(">", 0), "HardwareData %s has no CPU count", name)
	o.Expect(hardware.RAMMebibytes).To(o.BeNumerically(">", 0), "HardwareData %s has no memory", name)
	o.Expect(hardware.NIC).NotTo(o.BeEmpty(), "HardwareData %s has no NICs", name)

	if hardware.CPU.Arch != "" || hardware.CPU.Model != "" {
		e2e.Logf("Fast inspection CPU: architecture=%q model=%q count=%d", hardware.CPU.Arch, hardware.CPU.Model, hardware.CPU.Count)
	}
	for _, nic := range hardware.NIC {
		if nic.MAC != "" || nic.Model != "" || nic.PCIAddress != "" || nic.SpeedGbps != 0 {
			e2e.Logf("Fast inspection NIC: name=%q mac=%q model=%q speedGbps=%d pciAddress=%q", nic.Name, nic.MAC, nic.Model, nic.SpeedGbps, nic.PCIAddress)
		}
	}
	for _, disk := range hardware.Storage {
		if disk.SizeBytes != 0 {
			e2e.Logf("Fast inspection disk: name=%q sizeBytes=%d vendor=%q model=%q serialNumber=%q", disk.Name, disk.SizeBytes, disk.Vendor, disk.Model, disk.SerialNumber)
		}
	}
	if hardware.SystemVendor.Manufacturer != "" || hardware.SystemVendor.ProductName != "" || hardware.SystemVendor.SerialNumber != "" {
		e2e.Logf("Fast inspection system vendor: manufacturer=%q productName=%q serialNumber=%q", hardware.SystemVendor.Manufacturer, hardware.SystemVendor.ProductName, hardware.SystemVendor.SerialNumber)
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
		o.Expect(supported).NotTo(o.BeNil(), "no Redfish or iDRAC BareMetalHost found")
		o.Expect(supported.Spec.BMC.CredentialsName).NotTo(o.BeEmpty(), "BareMetalHost %s has no BMC credentialsName", supported.Metadata.Name)

		g.By("Accepting inspectionMode fast on a Redfish or iDRAC host")
		_, err := patchFastInspectionBMHDryRun(oc, supported.Metadata.Name, `{"spec":{"inspectionMode":"fast"}}`)
		o.Expect(err).NotTo(o.HaveOccurred())

		g.By("Rejecting an invalid inspectionMode")
		_, err = patchFastInspectionBMHDryRun(oc, supported.Metadata.Name, `{"spec":{"inspectionMode":"banana"}}`)
		o.Expect(err).To(o.HaveOccurred())

		g.By("Rejecting contradictory fast mode and disabled inspection annotation")
		output, err := patchFastInspectionBMHDryRun(oc, supported.Metadata.Name, `{"metadata":{"annotations":{"inspect.metal3.io":"disabled"}},"spec":{"inspectionMode":"fast"}}`)
		o.Expect(err).To(o.HaveOccurred())
		o.Expect(output).To(o.ContainSubstring("inspect.metal3.io annotation and inspectionMode field have contradicting values"))

		g.By("Rejecting fast inspection on an IPMI host")
		output, err = createFastInspectionIPMIDryRun(oc, *supported)
		o.Expect(err).To(o.HaveOccurred())
		o.Expect(output).To(o.ContainSubstring("BMC driver ipmi does not support fast (out-of-band) inspection"))

		g.By("Checking that an already-provisioned host still has HardwareData")
		foundProvisionedHardwareData := false
		for _, host := range hosts.Items {
			if host.Status.Provisioning.State != "provisioned" {
				continue
			}
			data, err := getFastInspectionHardwareData(oc, host.Metadata.Name)
			if err == nil && data.Spec.Hardware != nil {
				e2e.Logf("Provisioned BareMetalHost %s has HardwareData", host.Metadata.Name)
				foundProvisionedHardwareData = true
				break
			}
		}
		o.Expect(foundProvisionedHardwareData).To(o.BeTrue(), "no provisioned BareMetalHost with HardwareData found")
	})

	// author: snaoum@redhat.com
	g.It("Author:snaoum-High-METAL-1784-Inspect and re-inspect a host using fast out-of-band inspection [Serial][Disruptive]", func() {
		hosts := getFastInspectionBMHs(oc)
		var candidate *fastInspectionBMH
		for i := range hosts.Items {
			host := &hosts.Items[i]
			if host.Spec.InspectionMode == fastInspectionMode && host.Spec.ConsumerRef == nil && supportsFastInspection(host.Spec.BMC.Address) {
				candidate = host
				break
			}
		}
		if candidate == nil {
			g.Skip("No unconsumed Redfish or iDRAC BareMetalHost with inspectionMode fast found")
		}
		name := candidate.Metadata.Name
		e2e.Logf("Using BareMetalHost %s with BMC driver %s", name, bmcDriver(candidate.Spec.BMC.Address))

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
		err = oc.AsAdmin().WithoutNamespace().Run("delete").Args(
			"hardwaredata", name, "-n", machineAPINamespace, "--wait=true",
		).Execute()
		o.Expect(err).NotTo(o.HaveOccurred())
		_, err = oc.AsAdmin().WithoutNamespace().Run("annotate").Args(
			"baremetalhost", name, "-n", machineAPINamespace,
			fastInspectionAnnotation+"=", "--overwrite",
		).Output()
		o.Expect(err).NotTo(o.HaveOccurred())

		g.By("Waiting for re-inspection to enter inspecting and return to available")
		waitForFastInspectionState(oc, name, "inspecting", 20*time.Minute)
		reinspected := waitForFastInspectionState(oc, name, "available", 20*time.Minute)
		o.Expect(reinspected.Status.ErrorMessage).To(o.BeEmpty())
		o.Expect(reinspected.Spec.InspectionMode).To(o.Equal(fastInspectionMode))
		_, annotationPresent := reinspected.Metadata.Annotations[fastInspectionAnnotation]
		o.Expect(annotationPresent).To(o.BeFalse(), "inspection annotation was not removed")
		o.Expect(reinspected.Status.OperationHistory.Inspect.Start.After(initial.Status.OperationHistory.Inspect.End)).To(o.BeTrue(),
			"re-inspection start %s is not after initial inspection end %s",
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
