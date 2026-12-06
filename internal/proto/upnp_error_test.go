package proto

import (
	"strings"
	"testing"
)

func TestUPnPErrorHints(t *testing.T) {
	cases := []struct{ code, want string }{
		{"606", "secure mode"},
		{"718", "已被其它映射占用"},
		{"724", "内外网端口一致"},
		{"725", "永久租约"},
		{"501", "网关执行失败"},
	}
	for _, c := range cases {
		err := upnpError("AddPortMapping", c.code, "some description")
		if err == nil {
			t.Fatalf("code %s: nil error", c.code)
		}
		msg := err.Error()
		if !strings.Contains(msg, "upnp error "+c.code) {
			t.Fatalf("code %s: raw code missing from %q", c.code, msg)
		}
		if !strings.Contains(msg, c.want) {
			t.Fatalf("code %s: hint %q missing from %q", c.code, c.want, msg)
		}
	}
	// 未知错误码不应被加提示，但必须保留原始信息。
	msg := upnpError("AddPortMapping", "999", "custom").Error()
	if msg != "upnp error 999: custom" {
		t.Fatalf("unknown code message = %q", msg)
	}
}

// A 606 fault from a WANIPv6FirewallControl action must get the pinhole-specific
// hint, not the IPv4 secure-mode explanation: miniupnpd enforces
// InternalClient == control point address unconditionally, so the v4 advice
// ("放开 secure mode、换外部端口") sends the operator down the wrong path.
func TestUPnPErrorPinholeHints(t *testing.T) {
	msg := upnpError("AddPinhole", "606", "Action not authorized").Error()
	for _, want := range []string{"InternalClient", "IPv6 源地址", "无需端口映射"} {
		if !strings.Contains(msg, want) {
			t.Errorf("pinhole 606 hint missing %q in %q", want, msg)
		}
	}
	if strings.Contains(msg, "外部端口换成 1024 以上") {
		t.Errorf("pinhole 606 hint must not give the IPv4 external-port advice: %q", msg)
	}
	// Pinhole-specific codes keep their shared hints for pinhole actions.
	if msg := upnpError("AddPinhole", "702", "FirewallDisabled").Error(); !strings.Contains(msg, "IPv6 防火墙已关闭") {
		t.Errorf("pinhole 702 hint missing in %q", msg)
	}
}
