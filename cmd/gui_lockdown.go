package cmd

import (
	"context"
	"crypto/tls"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"runtime"
	"strings"
	"sync"
	"time"

	"howett.net/plist"
)

// The Wi-Fi switch lives on the phone, not in the GUI: iTunes' "Sync with this
// iPhone over Wi-Fi" writes EnableWifiConnections into the phone's lockdown
// domain com.apple.mobile.wireless_lockdown, and until it is set Apple's mux
// service does not hand the phone to the tools over the network at all. Doing
// the same thing here means one less reason to install iTunes.
//
// It is plain lockdown talk: connect to the phone's lockdownd through usbmuxd,
// StartSession with the certificates this computer already has in its pairing
// record, upgrade to TLS and send GetValue/SetValue.
const (
	lockdownServicePort = 62078
	wifiLockdownDomain  = "com.apple.mobile.wireless_lockdown"
	wifiLockdownKey     = "EnableWifiConnections"
	wifiLockdownLabel   = "ipatool-gui"

	// usbmuxd speaks plists when the first packet says so.
	muxPlistVersion = 1
	muxPlistMessage = 8
)

// errWifiConnectionsUnpaired says the phone has no pairing record here, so a
// session cannot be opened at all.
var errWifiConnectionsUnpaired = errors.New("телефон не сопряжён с этим компьютером")

// wifiConnectionsResult is what the install tab shows after asking the phone.
type wifiConnectionsResult struct {
	UDID    string `json:"udid"`
	Found   bool   `json:"found"`
	Enabled bool   `json:"enabled"`
	Error   string `json:"error,omitempty"`
}

// wifiConnectionsMu serialises the talk with the phone: a session is short, and
// two of them at once would only fight over the same connection.
var wifiConnectionsMu sync.Mutex

// wifiConnectionsEnabled asks the phone whether this computer may reach it over
// Wi-Fi. A phone that never had the value set answers "not found", which means
// the same as off.
func wifiConnectionsEnabled(udid string) (bool, error) {
	session, err := lockdownOpen(udid)
	if err != nil {
		return false, err
	}
	defer session.Close()

	response, err := session.request(map[string]any{
		"Request": "GetValue",
		"Domain":  wifiLockdownDomain,
		"Key":     wifiLockdownKey,
	})
	if err != nil {
		return false, err
	}

	if errorText := lockdownError(response); errorText != "" {
		// A phone that never had the box ticked holds no such value.
		if errorText == "MissingValue" {
			return false, nil
		}

		return false, errors.New(lockdownErrorText(errorText))
	}

	enabled, _ := response["Value"].(bool)

	return enabled, nil
}

// setWifiConnectionsEnabled turns the phone's Wi-Fi switch on or off.
func setWifiConnectionsEnabled(udid string, enabled bool) error {
	session, err := lockdownOpen(udid)
	if err != nil {
		return err
	}
	defer session.Close()

	response, err := session.request(map[string]any{
		"Request": "SetValue",
		"Domain":  wifiLockdownDomain,
		"Key":     wifiLockdownKey,
		"Value":   enabled,
	})
	if err != nil {
		return err
	}

	if errorText := lockdownError(response); errorText != "" {
		return errors.New(lockdownErrorText(errorText))
	}

	return nil
}

// lockdownError reads the Error key of a lockdownd answer.
func lockdownError(response map[string]any) string {
	text, _ := response["Error"].(string)

	return text
}

// lockdownErrorText turns the terse protocol errors into something a user can
// act on. Anything unknown is passed through untouched.
func lockdownErrorText(code string) string {
	switch code {
	case "InvalidHostID", "InvalidHostIDForSession", "SessionInactive":
		return errWifiConnectionsUnpaired.Error() + " — сначала выполните сопряжение"
	case "PairingDialogResponsePending":
		return "подтвердите запрос на телефоне и повторите"
	case "UserDeniedPairing":
		return "на телефоне отказано в доступе"
	case "PasswordProtected":
		return "телефон защищён паролем — разблокируйте его"
	case "InvalidService", "ImmutableValue":
		return "телефон не разрешает менять эту настройку: " + code
	}

	return code
}

// lockdownSession is one open session with a phone's lockdownd.
type lockdownSession struct {
	conn      net.Conn
	sessionID string
}

// Close stops the session and drops the connection. Both steps are best effort:
// the phone is going away anyway, and a failed StopSession only leaves a stale
// session that the device expires on its own.
func (s *lockdownSession) Close() {
	if s.sessionID != "" {
		_, _ = s.request(map[string]any{"Request": "StopSession", "SessionID": s.sessionID})
	}

	_ = s.conn.Close()
}

// request sends one lockdownd request and returns its answer.
func (s *lockdownSession) request(request map[string]any) (map[string]any, error) {
	request["Label"] = wifiLockdownLabel

	if err := writePlistPacket(s.conn, request); err != nil {
		return nil, err
	}

	return readPlistPacket(s.conn)
}

// lockdownOpen connects to the phone's lockdownd, starts a session with the
// pairing record this computer holds and, when the phone asks for it, upgrades
// the connection to TLS.
func lockdownOpen(udid string) (*lockdownSession, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	devices, err := usbmuxdDevices(ctx)
	if err != nil {
		return nil, err
	}

	device, ok := usbmuxdFind(devices, udid)
	if !ok {
		return nil, errors.New("телефон не найден в службе Apple — подключите его кабелем или проверьте Wi-Fi")
	}

	record, err := usbmuxdPairRecord(ctx, udid)
	if err != nil || record["HostID"] == nil {
		return nil, errWifiConnectionsUnpaired
	}

	conn, err := usbmuxdConnect(ctx, device.DeviceID, lockdownServicePort)
	if err != nil {
		return nil, err
	}

	session := &lockdownSession{conn: conn}

	// lockdownd only answers the full set of requests once it knows the client.
	if _, err := session.request(map[string]any{"Request": "QueryType"}); err != nil {
		_ = conn.Close()

		return nil, err
	}

	start := map[string]any{
		"Request": "StartSession",
		"HostID":  record["HostID"],
	}
	if buid, ok := record["SystemBUID"].(string); ok && buid != "" {
		start["SystemBUID"] = buid
	} else if buid, err := usbmuxdBUID(ctx); err == nil && buid != "" {
		start["SystemBUID"] = buid
	}

	response, err := session.request(start)
	if err != nil {
		_ = conn.Close()

		return nil, err
	}

	if errorText := lockdownError(response); errorText != "" {
		_ = conn.Close()

		if errorText == "InvalidHostID" {
			return nil, errWifiConnectionsUnpaired
		}

		return nil, errors.New(lockdownErrorText(errorText))
	}

	session.sessionID, _ = response["SessionID"].(string)

	if ssl, _ := response["EnableSessionSSL"].(bool); ssl {
		upgraded, err := lockdownUpgradeTLS(ctx, conn, record)
		if err != nil {
			_ = conn.Close()

			return nil, fmt.Errorf("не удалось защитить соединение с телефоном: %w", err)
		}

		session.conn = upgraded
	}

	return session, nil
}

// lockdownUpgradeTLS wraps the connection into TLS with the host certificate the
// pairing record holds. The device certificate is not verified: it is a
// self-signed Apple certificate that no system store knows, and the pairing
// record already proves which phone this is.
func lockdownUpgradeTLS(ctx context.Context, conn net.Conn, record map[string]any) (net.Conn, error) {
	certificate, ok := record["HostCertificate"].([]byte)
	privateKey, keyOK := record["HostPrivateKey"].([]byte)
	if !ok || !keyOK || len(certificate) == 0 || len(privateKey) == 0 {
		return nil, errWifiConnectionsUnpaired
	}

	pair, err := tls.X509KeyPair(certificate, privateKey)
	if err != nil {
		return nil, err
	}

	wrapped := tls.Client(conn, &tls.Config{
		Certificates: []tls.Certificate{pair},
		// See above: the phone's own certificate is self-signed.
		InsecureSkipVerify: true,
	})

	if err := wrapped.HandshakeContext(ctx); err != nil {
		return nil, err
	}

	return wrapped, nil
}

// usbmuxdAddress is where the mux service listens. The shim wins when it runs:
// it is the one that knows the phones Apple's service refuses to list.
func usbmuxdAddress() string {
	if netmuxdListening() {
		return fmt.Sprintf("127.0.0.1:%d", netmuxdPort)
	}

	if address := os.Getenv(netmuxdPortEnv); address != "" {
		return address
	}

	if runtime.GOOS == "windows" {
		return "127.0.0.1:27015"
	}

	return "UNIX:/var/run/usbmuxd"
}

// dialUsbmuxd opens the connection to the mux service.
func dialUsbmuxd(ctx context.Context) (net.Conn, error) {
	dialer := &net.Dialer{}

	address := usbmuxdAddress()

	if path, ok := strings.CutPrefix(address, "UNIX:"); ok {
		return dialer.DialContext(ctx, "unix", path)
	}

	return dialer.DialContext(ctx, "tcp", address)
}

// muxDevice is one device the mux service knows about.
type muxDevice struct {
	DeviceID       uint64
	UDID           string
	ConnectionType string
}

// usbmuxdFind looks a device up by its UDID.
func usbmuxdFind(devices []muxDevice, udid string) (muxDevice, bool) {
	for _, device := range devices {
		if device.UDID == udid {
			return device, true
		}
	}

	return muxDevice{}, false
}

// usbmuxdDevices asks the mux service for everything it currently has.
func usbmuxdDevices(ctx context.Context) ([]muxDevice, error) {
	response, conn, err := usbmuxdRequest(ctx, map[string]any{"MessageType": "ListDevices"})
	closeIfOpen(conn)

	if err != nil {
		return nil, err
	}

	entries, _ := response["DeviceList"].([]any)

	devices := make([]muxDevice, 0, len(entries))

	for _, entry := range entries {
		fields, ok := entry.(map[string]any)
		if !ok {
			continue
		}

		properties, _ := fields["Properties"].(map[string]any)

		device := muxDevice{UDID: plistText(properties["SerialNumber"])}
		if device.UDID == "" {
			device.UDID = plistText(fields["SerialNumber"])
		}

		device.ConnectionType = plistText(properties["ConnectionType"])
		if device.ConnectionType == "" {
			device.ConnectionType = plistText(fields["ConnectionType"])
		}

		device.DeviceID = plistNumber(fields["DeviceID"])
		if device.DeviceID == 0 {
			device.DeviceID = plistNumber(properties["DeviceID"])
		}

		if device.UDID == "" {
			continue
		}

		devices = append(devices, device)
	}

	return devices, nil
}

// usbmuxdBUID is the host id the mux service was started with.
func usbmuxdBUID(ctx context.Context) (string, error) {
	response, conn, err := usbmuxdRequest(ctx, map[string]any{"MessageType": "ReadBUID"})
	closeIfOpen(conn)

	if err != nil {
		return "", err
	}

	return plistText(response["BUID"]), nil
}

// usbmuxdPairRecord reads the pairing record this computer holds for a phone.
// The mux service keeps them, so there is no need to guess the directory.
func usbmuxdPairRecord(ctx context.Context, udid string) (map[string]any, error) {
	response, conn, err := usbmuxdRequest(ctx, map[string]any{
		"MessageType":  "ReadPairRecord",
		"PairRecordID": udid,
	})
	closeIfOpen(conn)

	if err != nil {
		return nil, err
	}

	data, _ := response["PairRecordData"].([]byte)
	if len(data) == 0 {
		return nil, errWifiConnectionsUnpaired
	}

	record := map[string]any{}
	if _, err := plist.Unmarshal(data, &record); err != nil {
		return nil, err
	}

	return record, nil
}

// closeIfOpen closes a connection that may never have been opened: a failed dial
// must not turn into a panic on a nil interface.
func closeIfOpen(conn net.Conn) {
	if conn != nil {
		_ = conn.Close()
	}
}

// usbmuxdRequest sends one plist request and reads one answer.
func usbmuxdRequest(ctx context.Context, request map[string]any) (map[string]any, net.Conn, error) {
	conn, err := dialUsbmuxd(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("служба Apple недоступна: %w", err)
	}

	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	}

	if err := writeMuxPacket(conn, request, 1); err != nil {
		_ = conn.Close()

		return nil, nil, err
	}

	response, err := readMuxPacket(conn)
	if err != nil {
		_ = conn.Close()

		return nil, nil, err
	}

	return response, conn, nil
}

// usbmuxdConnect asks the mux service to forward a connection to a port on the
// phone. The returned connection is the phone itself from then on.
func usbmuxdConnect(ctx context.Context, deviceID uint64, port uint16) (net.Conn, error) {
	conn, err := dialUsbmuxd(ctx)
	if err != nil {
		return nil, fmt.Errorf("служба Apple недоступна: %w", err)
	}

	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	}

	request := map[string]any{
		"MessageType": "Connect",
		"DeviceID":    deviceID,
		// The mux protocol wants the port in network byte order.
		"PortNumber": uint64(port<<8 | port>>8),
	}

	if err := writeMuxPacket(conn, request, 1); err != nil {
		_ = conn.Close()

		return nil, err
	}

	response, err := readMuxPacket(conn)
	if err != nil {
		_ = conn.Close()

		return nil, err
	}

	if result := plistNumber(response["Number"]); result != 0 {
		_ = conn.Close()

		return nil, fmt.Errorf("служба Apple не пустила к телефону (код %d)", result)
	}

	// The session must not inherit the short deadline of the handshake.
	_ = conn.SetDeadline(time.Time{})

	return conn, nil
}

// writeMuxPacket sends a plist message with the mux header.
func writeMuxPacket(conn net.Conn, message map[string]any, tag uint32) error {
	payload, err := plist.Marshal(message, plist.XMLFormat)
	if err != nil {
		return err
	}

	header := make([]byte, 16)
	binary.LittleEndian.PutUint32(header[0:], uint32(len(payload)+len(header)))
	binary.LittleEndian.PutUint32(header[4:], muxPlistVersion)
	binary.LittleEndian.PutUint32(header[8:], muxPlistMessage)
	binary.LittleEndian.PutUint32(header[12:], tag)

	if _, err := conn.Write(append(header, payload...)); err != nil {
		return err
	}

	return nil
}

// readMuxPacket reads one plist message with the mux header.
func readMuxPacket(conn net.Conn) (map[string]any, error) {
	header := make([]byte, 16)
	if _, err := io.ReadFull(conn, header); err != nil {
		return nil, err
	}

	length := int(binary.LittleEndian.Uint32(header[0:]))
	if length < len(header) || length > 4<<20 {
		return nil, fmt.Errorf("служба Apple ответила пакетом неверной длины (%d)", length)
	}

	payload := make([]byte, length-len(header))
	if _, err := io.ReadFull(conn, payload); err != nil {
		return nil, err
	}

	message := map[string]any{}
	if _, err := plist.Unmarshal(payload, &message); err != nil {
		return nil, err
	}

	return message, nil
}

// writePlistPacket sends one lockdownd message: a four byte length in front of
// the plist, both ways.
func writePlistPacket(conn net.Conn, message map[string]any) error {
	payload, err := plist.Marshal(message, plist.XMLFormat)
	if err != nil {
		return err
	}

	framed := make([]byte, 4+len(payload))
	binary.BigEndian.PutUint32(framed[0:], uint32(len(payload)))
	copy(framed[4:], payload)

	_, err = conn.Write(framed)

	return err
}

// readPlistPacket reads one lockdownd message.
func readPlistPacket(conn net.Conn) (map[string]any, error) {
	header := make([]byte, 4)
	if _, err := io.ReadFull(conn, header); err != nil {
		return nil, err
	}

	length := int(binary.BigEndian.Uint32(header))
	if length <= 0 || length > 4<<20 {
		return nil, fmt.Errorf("телефон ответил сообщением неверной длины (%d)", length)
	}

	payload := make([]byte, length)
	if _, err := io.ReadFull(conn, payload); err != nil {
		return nil, err
	}

	message := map[string]any{}
	if _, err := plist.Unmarshal(payload, &message); err != nil {
		return nil, err
	}

	return message, nil
}

// plistText reads a string out of a decoded plist, whatever shape it came in.
func plistText(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case []byte:
		return string(typed)
	}

	return ""
}

// plistNumber reads an integer out of a decoded plist.
func plistNumber(value any) uint64 {
	switch typed := value.(type) {
	case uint64:
		return typed
	case int64:
		return uint64(typed)
	case uint32:
		return uint64(typed)
	case int:
		return uint64(typed)
	}

	return 0
}

// handleAPIInstallWifiConnections reports or changes the phone's Wi-Fi switch.
func handleAPIInstallWifiConnections(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		wifiConnectionsResponse(w, r.URL.Query().Get("udid"), nil)
	case http.MethodPost:
		request := struct {
			UDID    string `json:"udid"`
			Enabled *bool  `json:"enabled"`
		}{}

		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			jsonError(w, http.StatusBadRequest, "invalid request body")
			return
		}

		wifiConnectionsResponse(w, request.UDID, request.Enabled)
	default:
		jsonError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

// wifiConnectionsResponse reads the switch and, when a value is given, writes it
// first, so the answer always describes the phone as it is now.
func wifiConnectionsResponse(w http.ResponseWriter, udid string, set *bool) {
	udid = strings.TrimSpace(udid)
	if udid == "" {
		jsonError(w, http.StatusBadRequest, "udid is required")
		return
	}

	wifiConnectionsMu.Lock()
	defer wifiConnectionsMu.Unlock()

	result := wifiConnectionsResult{UDID: udid}

	if set != nil {
		if err := setWifiConnectionsEnabled(udid, *set); err != nil {
			result.Error = err.Error()
			jsonResponse(w, http.StatusOK, result)

			return
		}
	}

	enabled, err := wifiConnectionsEnabled(udid)
	if err != nil {
		result.Error = err.Error()
	}

	result.Found = err == nil
	result.Enabled = enabled

	jsonResponse(w, http.StatusOK, result)
}
