package app

import (
	"fmt"
	"net/url"
	"runtime"
	"strings"
)

// feedbackDeviceDescription is deliberately restricted to the five public
// rc5 device-info fields. It never reads account or machine identities.
type feedbackDeviceDescription struct {
	platform, os, arch, cpu string
	physicalMemoryBytes     uint64
}

func formatFeedbackDeviceInfo(info feedbackDeviceDescription) string {
	fields := make([]string, 0, 5)
	for _, field := range [][2]string{{"platform", info.platform}, {"os", info.os}, {"app_arch", info.arch}, {"cpu", info.cpu}} {
		if field[1] != "" {
			fields = append(fields, field[0]+"="+field[1])
		}
	}
	if info.physicalMemoryBytes != 0 {
		fields = append(fields, fmt.Sprintf("memory_gib=%.1f", float64(info.physicalMemoryBytes)/(1<<30)))
	}
	return strings.Join(fields, "; ")
}

func readFeedbackDeviceInfo() string {
	info := nativeFeedbackDeviceDescription()
	info.platform, info.arch = runtime.GOOS, runtime.GOARCH
	if info.platform == "windows" {
		info.platform = "win32"
	}
	switch info.arch {
	case "amd64":
		info.arch = "x64"
	case "386":
		info.arch = "ia32"
	}
	return formatFeedbackDeviceInfo(info)
}

func feedbackQuestionnaireURL(deviceInfo string) string {
	// rc5 contactUrl keeps hide_device_info=1 and supplies prefill_device_info;
	// hiding the form field does not omit its submitted value.
	u, _ := url.Parse("https://trtgsjkv6r.feishu.cn/share/base/form/shrcnlCoGElW7MQznGy9r3YYXcg?hide_uid=1&hide_device_info=1&hide_harness_version=1")
	query := u.Query()
	if deviceInfo != "" {
		query.Set("prefill_device_info", deviceInfo)
	}
	u.RawQuery = query.Encode()
	return u.String()
}
