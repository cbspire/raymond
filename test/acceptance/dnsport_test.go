//go:build osintegration && darwin

package acceptance

import (
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	mdns "github.com/miekg/dns"
)

// Another DNS server keeps port 53 on every address while Raymond serves a custom
// port, its own dashboard hostname and an owned split-DNS resolver file.
func TestCustomDNSPortCoexistence(t *testing.T) {
	requireDisposable(t)
	if _, e := os.Lstat("/var/lib/raymond/state.json"); !os.IsNotExist(e) {
		t.Fatal("runner already has an installation; refusing to alter it")
	}
	other, e := net.ListenPacket("udp4", "0.0.0.0:53")
	if e != nil {
		t.Fatal(e)
	}
	tcp, e := net.Listen("tcp4", "0.0.0.0:53")
	if e != nil {
		t.Fatal(e)
	}
	answer := mdns.HandlerFunc(func(w mdns.ResponseWriter, q *mdns.Msg) {
		m := new(mdns.Msg)
		m.SetRcode(q, mdns.RcodeRefused)
		_ = w.WriteMsg(m)
	})
	udpServer, tcpServer := &mdns.Server{PacketConn: other, Handler: answer}, &mdns.Server{Listener: tcp, Handler: answer}
	go func() { _ = udpServer.ActivateAndServe() }()
	go func() { _ = tcpServer.ActivateAndServe() }()
	t.Cleanup(func() { _ = other.Close(); _ = tcp.Close() })

	packaged, e := os.ReadFile(candidate(t))
	if e != nil {
		t.Fatal(e)
	}
	dir, e := os.MkdirTemp("/var/lib", "raymond-dnsport-")
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	// Running as root without sudo's identity, install accepts only root's files.
	binary := filepath.Join(dir, "raymond")
	write(t, binary, packaged, 0755)
	path := filepath.Join(dir, "source.yaml")
	const zone = "raymond-acceptance.internal"
	source := "version: 1\nmain_domain: home." + zone + "\ndns:\n  zones: [" + zone + "]\n  listen: 127.0.0.43:%d\nroutes: []\n"
	write(t, path, []byte(fmt.Sprintf(source, 53)), 0644)
	if out, e := command(binary, "install", "--config", path); e == nil || !strings.Contains(string(out), "wildcard TCP listener conflicts with 127.0.0.43:53") {
		t.Errorf("wildcard DNS conflict on port 53 was not refused: %v %s", e, out)
	}
	write(t, path, []byte(fmt.Sprintf(source, 1053)), 0644)
	t.Cleanup(func() {
		if out, e := command(binary, "uninstall"); e != nil {
			t.Errorf("cleanup uninstall: %v\n%s", e, out)
		}
		if _, e := os.Lstat("/etc/resolver/" + zone); !os.IsNotExist(e) {
			t.Error("owned resolver file remains")
		}
	})
	must(t, binary, "install", "--config", path)
	must(t, binary, "start")
	resolver, e := os.ReadFile("/etc/resolver/" + zone)
	if e != nil || !strings.Contains(string(resolver), "nameserver 127.0.0.43\nport 1053\n") {
		t.Fatalf("resolver file: %s %v", resolver, e)
	}
	c := client()
	defer c.CloseIdleConnections()
	eventually(t, "dashboard on the custom domain through native DNS", func() error {
		res, e := c.Get("http://home." + zone + "/")
		if e != nil {
			return e
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		if res.StatusCode != 200 || !strings.Contains(string(b), `id="root"`) {
			return fmt.Errorf("HTTP %d", res.StatusCode)
		}
		return nil
	})
	q := new(mdns.Msg)
	q.SetQuestion("unrelated.invalid.", mdns.TypeA)
	if r, _, e := new(mdns.Client).Exchange(q, "127.0.0.1:53"); e != nil || r.Rcode != mdns.RcodeRefused {
		t.Fatal("the existing DNS server was disturbed", e)
	}
}
