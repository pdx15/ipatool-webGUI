package cmd

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/binary"
	"encoding/json"
	"encoding/pem"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"howett.net/plist"
)

// fakePhone is a usbmuxd and a lockdownd in one listener: it answers the mux
// requests the GUI makes, then plays the phone on the forwarded connection, TLS
// handshake included. It is how the Wi-Fi switch is tested without a phone.
type fakePhone struct {
	listener net.Listener

	udid string

	hostCertificate []byte
	hostKey         []byte
	devicePair      tls.Certificate

	mu sync.Mutex
	// value is the phone's EnableWifiConnections: nil means the key was never set.
	value any
	// sets records every value the GUI wrote.
	sets []bool
	// startSessionError is answered instead of a session, to test the failures.
	startSessionError string
	// pairRecordMissing hides the pairing record, like an unpaired phone.
	pairRecordMissing bool
	// sessionSSL is what StartSession reports.
	sessionSSL bool
	// clientCertSeen is true once the GUI presented the host certificate.
	clientCertSeen bool
}

// newFakePhone builds the phone and starts listening on a loopback port.
func newFakePhone(t *testing.T) *fakePhone {
	t.Helper()

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("cannot listen: %v", err)
	}

	hostCertificate, hostKey := makeCertificate(t, "ipatool test host")
	devicePair := makeKeyPair(t, "ipatool test phone")

	phone := &fakePhone{
		listener:        listener,
		udid:            "00008120-00010DEA0ED8C01E",
		hostCertificate: hostCertificate,
		hostKey:         hostKey,
		devicePair:      devicePair,
		sessionSSL:      true,
	}

	t.Cleanup(func() { _ = listener.Close() })

	go phone.serve()

	return phone
}

// address is what USBMUXD_SOCKET_ADDRESS is pointed at in the tests.
func (p *fakePhone) address() string {
	return p.listener.Addr().String()
}

// useFakePhone points the GUI at the fake phone for the duration of a test.
func (p *fakePhone) useFakePhone(t *testing.T) {
	t.Helper()

	if netmuxdListening() {
		t.Skip("a netmuxd shim is listening on the real port")
	}

	t.Setenv(netmuxdPortEnv, p.address())
}

// wifiValue reads the phone's current value without racing the server.
func (p *fakePhone) wifiValue() any {
	p.mu.Lock()
	defer p.mu.Unlock()

	return p.value
}

// written returns every value the GUI wrote.
func (p *fakePhone) written() []bool {
	p.mu.Lock()
	defer p.mu.Unlock()

	return append([]bool(nil), p.sets...)
}

// serve accepts connections until the listener closes.
func (p *fakePhone) serve() {
	for {
		conn, err := p.listener.Accept()
		if err != nil {
			return
		}

		go p.handle(conn)
	}
}

// handle answers one connection: first as the mux service, then as the phone.
func (p *fakePhone) handle(conn net.Conn) {
	defer func() { _ = conn.Close() }()
	_ = conn.SetDeadline(time.Now().Add(10 * time.Second))

	for {
		request, err := readMuxPacket(conn)
		if err != nil {
			return
		}

		switch plistText(request["MessageType"]) {
		case "ListDevices":
			device := map[string]any{
				"DeviceID":    uint64(7),
				"MessageType": "Attached",
				"Properties": map[string]any{
					"SerialNumber":   p.udid,
					"ConnectionType": "USB",
				},
			}

			if err := writeMuxPacket(conn, map[string]any{
				"DeviceList": []any{device},
			}, 1); err != nil {
				return
			}
		case "ReadPairRecord":
			if plistText(request["PairRecordID"]) != p.udid {
				_ = writeMuxPacket(conn, map[string]any{"Number": uint64(1)}, 1)
				return
			}

			p.mu.Lock()
			missing := p.pairRecordMissing
			p.mu.Unlock()

			if missing {
				_ = writeMuxPacket(conn, map[string]any{"Number": uint64(0)}, 1)
				return
			}

			record, err := plist.Marshal(map[string]any{
				"HostID":          "BUID-1",
				"SystemBUID":      "BUID-1",
				"HostCertificate": p.hostCertificate,
				"HostPrivateKey":  p.hostKey,
			}, plist.XMLFormat)
			if err != nil {
				return
			}

			if err := writeMuxPacket(conn, map[string]any{"PairRecordData": record}, 1); err != nil {
				return
			}
		case "ReadBUID":
			if err := writeMuxPacket(conn, map[string]any{"BUID": "BUID-1"}, 1); err != nil {
				return
			}
		case "Connect":
			// The mux protocol wants the port byte-swapped: 62078 is 0xf27e, so
			// the packet carries 0x7ef2. See libusbmuxd's send_connect_packet.
			const wantPort = 0x7ef2
			if port := plistNumber(request["PortNumber"]); port != wantPort {
				_ = writeMuxPacket(conn, map[string]any{"Number": uint64(1)}, 1)

				return
			}

			if err := writeMuxPacket(conn, map[string]any{
				"MessageType": "Result",
				"Number":      uint64(0),
			}, 1); err != nil {
				return
			}

			p.servePhone(conn)

			return
		default:
			_ = writeMuxPacket(conn, map[string]any{"Number": uint64(1)}, 1)

			return
		}
	}
}

// servePhone plays lockdownd: the plain phase, the TLS upgrade and the values.
func (p *fakePhone) servePhone(conn net.Conn) {
	for {
		request, err := readPlistPacket(conn)
		if err != nil {
			return
		}

		switch plistText(request["Request"]) {
		case "QueryType":
			if _, err := writePlistPacketReply(conn, map[string]any{"Type": "com.apple.mobile.lockdown"}); err != nil {
				return
			}
		case "StartSession":
			p.mu.Lock()
			failure := p.startSessionError
			ssl := p.sessionSSL
			p.mu.Unlock()

			if failure != "" {
				_, _ = writePlistPacketReply(conn, map[string]any{"Error": failure})

				return
			}

			response := map[string]any{"SessionID": "session-1"}
			if ssl {
				response["EnableSessionSSL"] = true
			}

			if _, err := writePlistPacketReply(conn, response); err != nil {
				return
			}

			if !ssl {
				continue
			}

			// The phone only accepts a client that holds the host certificate.
			server := tls.Server(conn, &tls.Config{
				Certificates: []tls.Certificate{p.devicePair},
				ClientAuth:   tls.RequireAnyClientCert,
				MinVersion:   tls.VersionTLS12,
			})

			if err := server.Handshake(); err != nil {
				return
			}

			p.mu.Lock()
			p.clientCertSeen = len(server.ConnectionState().PeerCertificates) > 0
			p.mu.Unlock()

			conn = server
		case "GetValue":
			if plistText(request["Domain"]) != wifiLockdownDomain || plistText(request["Key"]) != wifiLockdownKey {
				_, _ = writePlistPacketReply(conn, map[string]any{"Error": "InvalidArgument"})

				continue
			}

			value := p.wifiValue()
			if value == nil {
				_, _ = writePlistPacketReply(conn, map[string]any{"Error": "MissingValue"})

				continue
			}

			if _, err := writePlistPacketReply(conn, map[string]any{"Key": wifiLockdownKey, "Value": value}); err != nil {
				return
			}
		case "SetValue":
			if plistText(request["Domain"]) != wifiLockdownDomain || plistText(request["Key"]) != wifiLockdownKey {
				_, _ = writePlistPacketReply(conn, map[string]any{"Error": "InvalidArgument"})

				continue
			}

			value, ok := request["Value"].(bool)
			if !ok {
				_, _ = writePlistPacketReply(conn, map[string]any{"Error": "InvalidArgument"})

				continue
			}

			p.mu.Lock()
			p.value = value
			p.sets = append(p.sets, value)
			p.mu.Unlock()

			if _, err := writePlistPacketReply(conn, map[string]any{}); err != nil {
				return
			}
		case "StopSession":
			_, _ = writePlistPacketReply(conn, map[string]any{"Result": "Success"})

			return
		default:
			if _, err := writePlistPacketReply(conn, map[string]any{"Error": "UnknownRequest"}); err != nil {
				return
			}
		}
	}
}

// writePlistPacketReply is the server side half of the lockdownd framing.
func writePlistPacketReply(conn net.Conn, message map[string]any) (int, error) {
	payload, err := plist.Marshal(message, plist.XMLFormat)
	if err != nil {
		return 0, err
	}

	framed := make([]byte, 4+len(payload))
	binary.BigEndian.PutUint32(framed[0:], uint32(len(payload)))
	copy(framed[4:], payload)

	return conn.Write(framed)
}

// makeCertificate builds a self-signed host identity for the pairing record.
func makeCertificate(t *testing.T, name string) ([]byte, []byte) {
	t.Helper()

	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("cannot generate a key: %v", err)
	}

	template := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: name},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(24 * time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth, x509.ExtKeyUsageServerAuth},
		IsCA:         true,
	}

	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatalf("cannot create a certificate: %v", err)
	}

	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatalf("cannot marshal the key: %v", err)
	}

	certificatePEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})

	return certificatePEM, keyPEM
}

// makeKeyPair builds a usable certificate and key for the TLS server side.
func makeKeyPair(t *testing.T, name string) tls.Certificate {
	t.Helper()

	certificatePEM, keyPEM := makeCertificate(t, name)

	pair, err := tls.X509KeyPair(certificatePEM, keyPEM)
	if err != nil {
		t.Fatalf("cannot build a key pair: %v", err)
	}

	return pair
}

func TestWifiConnectionsRoundTrip(t *testing.T) {
	phone := newFakePhone(t)
	phone.useFakePhone(t)

	// A phone that never had the box ticked holds no value at all.
	enabled, err := wifiConnectionsEnabled(phone.udid)
	if err != nil {
		t.Fatalf("reading the value failed: %v", err)
	}

	if enabled {
		t.Fatalf("a phone without the key must read as off")
	}

	if err := setWifiConnectionsEnabled(phone.udid, true); err != nil {
		t.Fatalf("turning it on failed: %v", err)
	}

	enabled, err = wifiConnectionsEnabled(phone.udid)
	if err != nil {
		t.Fatalf("reading the value back failed: %v", err)
	}

	if !enabled {
		t.Fatalf("the value did not stick: %v", phone.wifiValue())
	}

	if err := setWifiConnectionsEnabled(phone.udid, false); err != nil {
		t.Fatalf("turning it off failed: %v", err)
	}

	if written := phone.written(); len(written) != 2 || !written[0] || written[1] {
		t.Fatalf("written values = %v, want [true false]", written)
	}

	phone.mu.Lock()
	clientCertificate := phone.clientCertSeen
	phone.mu.Unlock()

	if !clientCertificate {
		t.Fatalf("the GUI never presented the host certificate from the pairing record")
	}
}

func TestWifiConnectionsNeedAPairingRecord(t *testing.T) {
	phone := newFakePhone(t)
	phone.useFakePhone(t)
	phone.pairRecordMissing = true

	_, err := wifiConnectionsEnabled(phone.udid)
	if err == nil || !strings.Contains(err.Error(), "не сопряжён") {
		t.Fatalf("error = %v, want the unpaired explanation", err)
	}
}

func TestWifiConnectionsReportARejectedHost(t *testing.T) {
	phone := newFakePhone(t)
	phone.useFakePhone(t)
	phone.startSessionError = "InvalidHostID"

	_, err := wifiConnectionsEnabled(phone.udid)
	if err == nil || !strings.Contains(err.Error(), "не сопряжён") {
		t.Fatalf("error = %v, want the unpaired explanation", err)
	}
}

func TestWifiConnectionsReportAnUnknownPhone(t *testing.T) {
	phone := newFakePhone(t)
	phone.useFakePhone(t)

	_, err := wifiConnectionsEnabled("00008110-001A2C3E0E91802E")
	if err == nil || !strings.Contains(err.Error(), "не найден") {
		t.Fatalf("error = %v, want the missing device explanation", err)
	}
}

func TestWifiConnectionsHandler(t *testing.T) {
	phone := newFakePhone(t)
	phone.useFakePhone(t)

	// Read first: off, because the phone has no such value yet.
	recorder := httptest.NewRecorder()
	handleAPIInstallWifiConnections(recorder, httptest.NewRequest(http.MethodGet, "/api/install/wifi-connections?udid="+phone.udid, nil))

	var result wifiConnectionsResult
	if err := json.Unmarshal(recorder.Body.Bytes(), &result); err != nil {
		t.Fatalf("cannot read the answer: %v (%s)", err, recorder.Body.String())
	}

	if result.Error != "" || !result.Found || result.Enabled {
		t.Fatalf("result = %+v, want a readable off value", result)
	}

	// Write: on.
	recorder = httptest.NewRecorder()
	body := strings.NewReader(`{"udid":"` + phone.udid + `","enabled":true}`)
	handleAPIInstallWifiConnections(recorder, httptest.NewRequest(http.MethodPost, "/api/install/wifi-connections", body))

	if err := json.Unmarshal(recorder.Body.Bytes(), &result); err != nil {
		t.Fatalf("cannot read the answer: %v (%s)", err, recorder.Body.String())
	}

	if result.Error != "" || !result.Found || !result.Enabled {
		t.Fatalf("result = %+v, want the value on", result)
	}

	// A request without a device is a client mistake, not a broken phone.
	recorder = httptest.NewRecorder()
	handleAPIInstallWifiConnections(recorder, httptest.NewRequest(http.MethodGet, "/api/install/wifi-connections", nil))

	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", recorder.Code)
	}

	recorder = httptest.NewRecorder()
	handleAPIInstallWifiConnections(recorder, httptest.NewRequest(http.MethodDelete, "/api/install/wifi-connections", nil))

	if recorder.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d, want 405", recorder.Code)
	}
}

func TestUsbmuxdDevicesAreParsed(t *testing.T) {
	phone := newFakePhone(t)
	phone.useFakePhone(t)

	devices, err := usbmuxdDevices(t.Context())
	if err != nil {
		t.Fatalf("listing failed: %v", err)
	}

	if len(devices) != 1 || devices[0].UDID != phone.udid || devices[0].DeviceID != 7 {
		t.Fatalf("devices = %+v, want the fake phone", devices)
	}

	if devices[0].ConnectionType != "USB" {
		t.Fatalf("connection type = %q, want USB", devices[0].ConnectionType)
	}
}

// The protocol helpers must survive a connection that dies mid-packet.
func TestMuxPacketRejectsShortReads(t *testing.T) {
	server, client := net.Pipe()
	defer func() { _ = server.Close() }()
	defer func() { _ = client.Close() }()

	go func() {
		_, _ = server.Write([]byte{0xff, 0xff, 0xff, 0xff})
		_ = server.Close()
	}()

	if _, err := readMuxPacket(client); err == nil {
		t.Fatalf("a four byte header was accepted as a packet")
	}

	if _, err := io.ReadAll(client); err != nil && !strings.Contains(err.Error(), "closed") {
		t.Fatalf("unexpected read error: %v", err)
	}
}
