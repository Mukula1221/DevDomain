package app

import (
	"strings"
	"testing"
	"time"
)

func TestOptionsFromEnv(t *testing.T) {
	o, err := OptionsFromEnv("0.1.0")
	if err != nil || o.MCPWait != 90*time.Second || o.MCPMaxText != 20_000 {
		t.Errorf("預設值不對：%s %d %v", o.MCPWait, o.MCPMaxText, err)
	}
	t.Setenv("DEVDOMAIN_MCP_WAIT", "3m")
	t.Setenv("DEVDOMAIN_MCP_MAX_TEXT", "50000")
	if o, err = OptionsFromEnv("0.1.0"); err != nil || o.MCPWait != 3*time.Minute || o.MCPMaxText != 50_000 {
		t.Errorf("得到 %s %d %v", o.MCPWait, o.MCPMaxText, err)
	}
	for name, values := range map[string][]string{"DEVDOMAIN_MCP_WAIT": {"90", "很久", "0s", "2h"}, "DEVDOMAIN_MCP_MAX_TEXT": {"10", "多一點", "9999999"}} {
		for _, v := range values {
			t.Run(name+"="+v, func(t *testing.T) {
				t.Setenv(name, v)
				if _, err := OptionsFromEnv("0.1.0"); err == nil || !strings.Contains(err.Error(), name+"="+v) || !strings.Contains(err.Error(), "例如") {
					t.Errorf("要說哪裡不對、怎麼填，得到 %v", err)
				}
			})
		}
	}
}
