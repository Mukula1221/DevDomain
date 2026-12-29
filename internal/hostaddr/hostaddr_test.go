package hostaddr

import (
	"net"
	"net/http/httptest"
	"testing"

	"devdomain/internal/config"
)

func port(t *testing.T, addr net.Addr) int { return addr.(*net.TCPAddr).Port }

func TestDetectFindsOnlyOurselves(t *testing.T) {
	me := httptest.NewServer(PingHandler("token-1"))
	defer me.Close()
	p := port(t, me.Listener.Addr())

	if got, ok := Detect(t.Context(), []string{"no-such-host.invalid", "127.0.0.1", "localhost"}, p, "token-1"); !ok || got != "127.0.0.1" {
		t.Errorf("得到 %q %v；要照順序選第一個連得回來的", got, ok)
	}
	if got, ok := Detect(t.Context(), []string{"127.0.0.1"}, p, "token-2"); ok {
		t.Errorf("連到別的服務不能算數，得到 %q", got)
	}
	if _, ok := Detect(t.Context(), []string{"no-such-host.invalid"}, p, "token-1"); ok {
		t.Error("都連不到時要說找不到")
	}
}

func TestCheck(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	open := port(t, l.Addr())
	local := config.Target{Host: "localhost", Port: open, Local: true}
	if got := Check(t.Context(), local, "127.0.0.1"); got != Reachable {
		t.Errorf("得到 %s", got)
	}
	l.Close()
	if got := Check(t.Context(), local, "127.0.0.1"); got != Refused {
		t.Errorf("得到 %s", got)
	}
	if got := Check(t.Context(), config.Target{Host: "no-such-host.invalid", Port: 80}, "127.0.0.1"); got != Unresolved {
		t.Errorf("得到 %s", got)
	}
}

func TestGateway(t *testing.T) {
	table := "Iface\tDestination\tGateway \tFlags\tRefCnt\tUse\tMetric\tMask\t\tMTU\tWindow\tIRTT\n" +
		"eth0\t0004590A\t00000000\t0001\t0\t0\t0\t00FFFFFF\t0\t0\t0\n" +
		"eth0\t00000000\t0104590A\t0003\t0\t0\t100\t00000000\t0\t0\t0\n"
	if got := gatewayIn(table); got != "10.89.4.1" {
		t.Errorf("得到 %q", got)
	}
	for _, none := range []string{"", "Iface\tDestination\tGateway\n", "eth0\t00000000\tzz\n"} {
		if got := gatewayIn(none); got != "" {
			t.Errorf("沒有出口時得到 %q", got)
		}
	}
}

func TestListenHint(t *testing.T) {
	if got := ListenHint(true); got != "127.0.0.1" {
		t.Errorf("偵測得到時得到 %s", got)
	}
	if got := addressOf("localhost"); got != "127.0.0.1" {
		t.Errorf("要用 hosts 檔裡的位址，得到 %s", got)
	}
	if got := addressOf("nothing.invalid"); got != "0.0.0.0" {
		t.Errorf("找不到時得到 %s", got)
	}
}
