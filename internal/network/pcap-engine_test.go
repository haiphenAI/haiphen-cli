package network

import (
	"encoding/binary"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// ---------------------------------------------------------------------------
// Helpers: build synthetic PCAP data from byte literals
// ---------------------------------------------------------------------------

// buildPcapGlobalHeader returns a 24-byte PCAP global header.
func buildPcapGlobalHeader(magic uint32, byteOrder binary.ByteOrder, linkType uint32) []byte {
	buf := make([]byte, 24)
	byteOrder.PutUint32(buf[0:4], magic)
	byteOrder.PutUint16(buf[4:6], 2)  // version major
	byteOrder.PutUint16(buf[6:8], 4)  // version minor
	// thiszone (4), sigfigs (4) both zero
	byteOrder.PutUint32(buf[16:20], 65535) // snaplen
	byteOrder.PutUint32(buf[20:24], linkType)
	return buf
}

// buildPcapPacketHeader returns a 16-byte PCAP per-packet header.
func buildPcapPacketHeader(tsSec, tsUsec, capLen, origLen uint32, byteOrder binary.ByteOrder) []byte {
	buf := make([]byte, 16)
	byteOrder.PutUint32(buf[0:4], tsSec)
	byteOrder.PutUint32(buf[4:8], tsUsec)
	byteOrder.PutUint32(buf[8:12], capLen)
	byteOrder.PutUint32(buf[12:16], origLen)
	return buf
}

// buildEthernetFrame wraps an IP packet with a 14-byte Ethernet header.
func buildEthernetFrame(etherType uint16, ipPacket []byte) []byte {
	frame := make([]byte, 14+len(ipPacket))
	// dst MAC (6 bytes) + src MAC (6 bytes) — all zeros fine for testing
	binary.BigEndian.PutUint16(frame[12:14], etherType)
	copy(frame[14:], ipPacket)
	return frame
}

// buildVLANFrame wraps an IP packet with Ethernet + one 802.1Q VLAN tag.
func buildVLANFrame(vlanID uint16, innerEtherType uint16, ipPacket []byte) []byte {
	frame := make([]byte, 18+len(ipPacket))
	// dst MAC (6) + src MAC (6) = 12 bytes zeros
	binary.BigEndian.PutUint16(frame[12:14], etherTypeVLAN)
	binary.BigEndian.PutUint16(frame[14:16], vlanID) // TCI
	binary.BigEndian.PutUint16(frame[16:18], innerEtherType)
	copy(frame[18:], ipPacket)
	return frame
}

// buildIPv4TCPPacket creates a minimal IPv4+TCP packet with payload.
func buildIPv4TCPPacket(srcIP, dstIP net.IP, srcPort, dstPort uint16, payload []byte) []byte {
	// TCP header: 20 bytes minimum (data offset = 5 words)
	tcpHdr := make([]byte, 20)
	binary.BigEndian.PutUint16(tcpHdr[0:2], srcPort)
	binary.BigEndian.PutUint16(tcpHdr[2:4], dstPort)
	tcpHdr[12] = 5 << 4 // data offset = 5 (20 bytes)
	tcp := append(tcpHdr, payload...)

	totalLen := 20 + len(tcp) // IPv4 header + TCP + payload
	ipHdr := make([]byte, 20)
	ipHdr[0] = 0x45 // version 4, IHL 5
	binary.BigEndian.PutUint16(ipHdr[2:4], uint16(totalLen))
	ipHdr[9] = ipProtoTCP
	copy(ipHdr[12:16], srcIP.To4())
	copy(ipHdr[16:20], dstIP.To4())

	return append(ipHdr, tcp...)
}

// buildIPv4UDPPacket creates a minimal IPv4+UDP packet with payload.
func buildIPv4UDPPacket(srcIP, dstIP net.IP, srcPort, dstPort uint16, payload []byte) []byte {
	udpLen := 8 + len(payload)
	udpHdr := make([]byte, 8)
	binary.BigEndian.PutUint16(udpHdr[0:2], srcPort)
	binary.BigEndian.PutUint16(udpHdr[2:4], dstPort)
	binary.BigEndian.PutUint16(udpHdr[4:6], uint16(udpLen))
	udp := append(udpHdr, payload...)

	totalLen := 20 + len(udp)
	ipHdr := make([]byte, 20)
	ipHdr[0] = 0x45
	binary.BigEndian.PutUint16(ipHdr[2:4], uint16(totalLen))
	ipHdr[9] = ipProtoUDP
	copy(ipHdr[12:16], srcIP.To4())
	copy(ipHdr[16:20], dstIP.To4())

	return append(ipHdr, udp...)
}

// buildIPv6TCPPacket creates a minimal IPv6+TCP packet with payload.
func buildIPv6TCPPacket(srcIP, dstIP net.IP, srcPort, dstPort uint16, payload []byte) []byte {
	tcpHdr := make([]byte, 20)
	binary.BigEndian.PutUint16(tcpHdr[0:2], srcPort)
	binary.BigEndian.PutUint16(tcpHdr[2:4], dstPort)
	tcpHdr[12] = 5 << 4
	tcp := append(tcpHdr, payload...)

	ipHdr := make([]byte, 40)
	ipHdr[0] = 0x60 // version 6
	binary.BigEndian.PutUint16(ipHdr[4:6], uint16(len(tcp)))
	ipHdr[6] = ipProtoTCP // next header
	ipHdr[7] = 64         // hop limit
	copy(ipHdr[8:24], srcIP.To16())
	copy(ipHdr[24:40], dstIP.To16())

	return append(ipHdr, tcp...)
}

// writeTempFile writes data to a temporary file and returns the path.
func writeTempFile(t *testing.T, name string, data []byte) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, data, 0644); err != nil {
		t.Fatalf("write temp file: %v", err)
	}
	return path
}

// buildTestPcap creates a minimal PCAP file with the given Ethernet frames.
// Each frame gets a sequential timestamp starting at baseSec.
func buildTestPcap(magic uint32, byteOrder binary.ByteOrder, baseSec uint32, frames [][]byte) []byte {
	var data []byte
	data = append(data, buildPcapGlobalHeader(magic, byteOrder, linkTypeEthernet)...)
	for i, frame := range frames {
		ts := baseSec + uint32(i)
		hdr := buildPcapPacketHeader(ts, 0, uint32(len(frame)), uint32(len(frame)), byteOrder)
		data = append(data, hdr...)
		data = append(data, frame...)
	}
	return data
}

// ---------------------------------------------------------------------------
// Tests: PCAP global header parsing
// ---------------------------------------------------------------------------

func TestReadPackets_PcapGlobalHeader_LE(t *testing.T) {
	ip := buildIPv4TCPPacket(
		net.IPv4(10, 0, 0, 1), net.IPv4(10, 0, 0, 2),
		12345, 80, []byte("GET / HTTP/1.1\r\n"),
	)
	frame := buildEthernetFrame(etherTypeIPv4, ip)
	pcapData := buildTestPcap(pcapMagicLE, binary.LittleEndian, 1700000000, [][]byte{frame})

	path := writeTempFile(t, "test.pcap", pcapData)
	pkts, err := ReadPackets(path, nil)
	if err != nil {
		t.Fatalf("ReadPackets: %v", err)
	}
	if len(pkts) != 1 {
		t.Fatalf("expected 1 packet, got %d", len(pkts))
	}
	if pkts[0].DstPort != 80 {
		t.Errorf("expected dst port 80, got %d", pkts[0].DstPort)
	}
}

func TestReadPackets_PcapGlobalHeader_BE(t *testing.T) {
	ip := buildIPv4TCPPacket(
		net.IPv4(10, 0, 0, 1), net.IPv4(10, 0, 0, 2),
		12345, 443, []byte("hello"),
	)
	frame := buildEthernetFrame(etherTypeIPv4, ip)
	// A big-endian PCAP file writes the canonical magic 0xa1b2c3d4 in
	// big-endian byte order, producing on-disk bytes a1 b2 c3 d4.
	// When the reader interprets those bytes as LE it sees 0xd4c3b2a1
	// (pcapMagicBE), which signals "rest of file is big-endian".
	pcapData := buildTestPcap(0xa1b2c3d4, binary.BigEndian, 1700000000, [][]byte{frame})

	path := writeTempFile(t, "test_be.pcap", pcapData)
	pkts, err := ReadPackets(path, nil)
	if err != nil {
		t.Fatalf("ReadPackets: %v", err)
	}
	if len(pkts) != 1 {
		t.Fatalf("expected 1 packet, got %d", len(pkts))
	}
	if pkts[0].DstPort != 443 {
		t.Errorf("expected dst port 443, got %d", pkts[0].DstPort)
	}
}

// ---------------------------------------------------------------------------
// Tests: Ethernet frame parsing with/without VLAN tags
// ---------------------------------------------------------------------------

func TestParseEthernet_NoVLAN(t *testing.T) {
	ip := buildIPv4TCPPacket(
		net.IPv4(192, 168, 1, 10), net.IPv4(192, 168, 1, 20),
		5000, 8080, []byte("data"),
	)
	frame := buildEthernetFrame(etherTypeIPv4, ip)
	pkt, ok := parseEthernet(frame, 123456789)
	if !ok {
		t.Fatal("parseEthernet returned false")
	}
	if pkt.SrcPort != 5000 || pkt.DstPort != 8080 {
		t.Errorf("ports: got %d:%d, want 5000:8080", pkt.SrcPort, pkt.DstPort)
	}
	if !pkt.SrcIP.Equal(net.IPv4(192, 168, 1, 10)) {
		t.Errorf("src IP: got %s", pkt.SrcIP)
	}
}

func TestParseEthernet_WithVLAN(t *testing.T) {
	ip := buildIPv4UDPPacket(
		net.IPv4(10, 1, 1, 1), net.IPv4(10, 1, 1, 2),
		53, 1053, []byte("dns-query"),
	)
	frame := buildVLANFrame(100, etherTypeIPv4, ip)
	pkt, ok := parseEthernet(frame, 0)
	if !ok {
		t.Fatal("parseEthernet with VLAN returned false")
	}
	if pkt.Protocol != "UDP" {
		t.Errorf("expected UDP, got %s", pkt.Protocol)
	}
	if pkt.SrcPort != 53 || pkt.DstPort != 1053 {
		t.Errorf("ports: got %d:%d, want 53:1053", pkt.SrcPort, pkt.DstPort)
	}
}

func TestParseEthernet_QinQ(t *testing.T) {
	// Double-tagged: outer VLAN + inner VLAN + IPv4
	ip := buildIPv4TCPPacket(
		net.IPv4(10, 0, 0, 1), net.IPv4(10, 0, 0, 2),
		1234, 80, []byte("GET /"),
	)
	// Build manually: Ethernet header with outer VLAN -> inner VLAN -> IPv4
	frame := make([]byte, 22+len(ip))
	// dst MAC (6) + src MAC (6) = 12 zeros
	binary.BigEndian.PutUint16(frame[12:14], etherTypeVLAN) // outer VLAN tag
	binary.BigEndian.PutUint16(frame[14:16], 100)           // outer TCI
	binary.BigEndian.PutUint16(frame[16:18], etherTypeVLAN) // inner VLAN tag
	binary.BigEndian.PutUint16(frame[18:20], 200)           // inner TCI
	binary.BigEndian.PutUint16(frame[20:22], etherTypeIPv4) // actual EtherType
	copy(frame[22:], ip)

	pkt, ok := parseEthernet(frame, 0)
	if !ok {
		t.Fatal("parseEthernet with QinQ returned false")
	}
	if pkt.DstPort != 80 {
		t.Errorf("expected dst port 80, got %d", pkt.DstPort)
	}
}

func TestParseEthernet_TooShort(t *testing.T) {
	_, ok := parseEthernet([]byte{0, 0, 0}, 0)
	if ok {
		t.Fatal("expected false for short frame")
	}
}

// ---------------------------------------------------------------------------
// Tests: IPv4 + TCP packet extraction
// ---------------------------------------------------------------------------

func TestParseIPv4TCP(t *testing.T) {
	payload := []byte("Hello, World!")
	ip := buildIPv4TCPPacket(
		net.IPv4(172, 16, 0, 1), net.IPv4(172, 16, 0, 2),
		9000, 443, payload,
	)
	pkt, ok := parseIPv4(ip, 42)
	if !ok {
		t.Fatal("parseIPv4 returned false")
	}
	if pkt.Protocol != "TCP" {
		t.Errorf("expected TCP, got %s", pkt.Protocol)
	}
	if pkt.SrcPort != 9000 || pkt.DstPort != 443 {
		t.Errorf("ports: got %d:%d", pkt.SrcPort, pkt.DstPort)
	}
	if !pkt.SrcIP.Equal(net.IPv4(172, 16, 0, 1)) {
		t.Errorf("src IP: %s", pkt.SrcIP)
	}
	if !pkt.DstIP.Equal(net.IPv4(172, 16, 0, 2)) {
		t.Errorf("dst IP: %s", pkt.DstIP)
	}
	if string(pkt.Payload) != string(payload) {
		t.Errorf("payload: got %q, want %q", pkt.Payload, payload)
	}
	if pkt.TimestampNS != 42 {
		t.Errorf("timestamp: got %d", pkt.TimestampNS)
	}
}

func TestParseIPv4UDP(t *testing.T) {
	payload := []byte{0x01, 0x02, 0x03}
	ip := buildIPv4UDPPacket(
		net.IPv4(10, 0, 0, 1), net.IPv4(10, 0, 0, 2),
		5353, 5353, payload,
	)
	pkt, ok := parseIPv4(ip, 0)
	if !ok {
		t.Fatal("parseIPv4 returned false for UDP")
	}
	if pkt.Protocol != "UDP" {
		t.Errorf("expected UDP, got %s", pkt.Protocol)
	}
	if string(pkt.Payload) != string(payload) {
		t.Errorf("payload mismatch")
	}
}

func TestParseIPv4_TooShort(t *testing.T) {
	_, ok := parseIPv4([]byte{0x45, 0, 0}, 0)
	if ok {
		t.Fatal("expected false for short IPv4")
	}
}

// ---------------------------------------------------------------------------
// Tests: IPv6 + TCP packet extraction
// ---------------------------------------------------------------------------

func TestParseIPv6TCP(t *testing.T) {
	srcIP := net.ParseIP("2001:db8::1")
	dstIP := net.ParseIP("2001:db8::2")
	payload := []byte("ipv6-payload")

	ip6 := buildIPv6TCPPacket(srcIP, dstIP, 8080, 443, payload)
	frame := buildEthernetFrame(etherTypeIPv6, ip6)

	pkt, ok := parseEthernet(frame, 999)
	if !ok {
		t.Fatal("parseEthernet returned false for IPv6")
	}
	if pkt.Protocol != "TCP" {
		t.Errorf("expected TCP, got %s", pkt.Protocol)
	}
	if !pkt.SrcIP.Equal(srcIP) {
		t.Errorf("src IP: got %s, want %s", pkt.SrcIP, srcIP)
	}
	if !pkt.DstIP.Equal(dstIP) {
		t.Errorf("dst IP: got %s, want %s", pkt.DstIP, dstIP)
	}
	if pkt.SrcPort != 8080 || pkt.DstPort != 443 {
		t.Errorf("ports: got %d:%d", pkt.SrcPort, pkt.DstPort)
	}
	if string(pkt.Payload) != string(payload) {
		t.Errorf("payload: got %q", pkt.Payload)
	}
}

// ---------------------------------------------------------------------------
// Tests: Filter by port
// ---------------------------------------------------------------------------

func TestFilter_ByPort(t *testing.T) {
	frames := [][]byte{
		buildEthernetFrame(etherTypeIPv4, buildIPv4TCPPacket(
			net.IPv4(10, 0, 0, 1), net.IPv4(10, 0, 0, 2),
			12345, 80, []byte("http"),
		)),
		buildEthernetFrame(etherTypeIPv4, buildIPv4TCPPacket(
			net.IPv4(10, 0, 0, 1), net.IPv4(10, 0, 0, 3),
			12346, 443, []byte("https"),
		)),
		buildEthernetFrame(etherTypeIPv4, buildIPv4UDPPacket(
			net.IPv4(10, 0, 0, 1), net.IPv4(10, 0, 0, 4),
			12347, 53, []byte("dns"),
		)),
	}
	pcapData := buildTestPcap(pcapMagicLE, binary.LittleEndian, 1700000000, frames)
	path := writeTempFile(t, "filter_port.pcap", pcapData)

	tests := []struct {
		name     string
		port     uint16
		wantLen  int
		wantPort uint16
	}{
		{"port 80", 80, 1, 80},
		{"port 443", 443, 1, 443},
		{"port 53", 53, 1, 53},
		{"port 12345 (src match)", 12345, 1, 80},
		{"port 9999 (no match)", 9999, 0, 0},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pkts, err := ReadPackets(path, &Filter{Port: tt.port})
			if err != nil {
				t.Fatalf("ReadPackets: %v", err)
			}
			if len(pkts) != tt.wantLen {
				t.Fatalf("expected %d packets, got %d", tt.wantLen, len(pkts))
			}
		})
	}
}

// ---------------------------------------------------------------------------
// Tests: Filter by protocol
// ---------------------------------------------------------------------------

func TestFilter_ByProtocol(t *testing.T) {
	frames := [][]byte{
		buildEthernetFrame(etherTypeIPv4, buildIPv4TCPPacket(
			net.IPv4(10, 0, 0, 1), net.IPv4(10, 0, 0, 2),
			1000, 80, []byte("tcp-data"),
		)),
		buildEthernetFrame(etherTypeIPv4, buildIPv4UDPPacket(
			net.IPv4(10, 0, 0, 1), net.IPv4(10, 0, 0, 3),
			2000, 53, []byte("udp-data"),
		)),
		buildEthernetFrame(etherTypeIPv4, buildIPv4TCPPacket(
			net.IPv4(10, 0, 0, 1), net.IPv4(10, 0, 0, 4),
			3000, 443, []byte("more-tcp"),
		)),
	}
	pcapData := buildTestPcap(pcapMagicLE, binary.LittleEndian, 1700000000, frames)
	path := writeTempFile(t, "filter_proto.pcap", pcapData)

	tests := []struct {
		proto   string
		wantLen int
	}{
		{"TCP", 2},
		{"UDP", 1},
		{"", 3},
	}

	for _, tt := range tests {
		t.Run(tt.proto, func(t *testing.T) {
			pkts, err := ReadPackets(path, &Filter{Protocol: tt.proto})
			if err != nil {
				t.Fatalf("ReadPackets: %v", err)
			}
			if len(pkts) != tt.wantLen {
				t.Fatalf("proto=%q: expected %d packets, got %d", tt.proto, tt.wantLen, len(pkts))
			}
		})
	}
}

// ---------------------------------------------------------------------------
// Tests: Filter by time range
// ---------------------------------------------------------------------------

func TestFilter_ByTimeRange(t *testing.T) {
	baseSec := uint32(1700000000)
	frames := [][]byte{
		buildEthernetFrame(etherTypeIPv4, buildIPv4TCPPacket(
			net.IPv4(10, 0, 0, 1), net.IPv4(10, 0, 0, 2),
			1000, 80, []byte("pkt0"),
		)),
		buildEthernetFrame(etherTypeIPv4, buildIPv4TCPPacket(
			net.IPv4(10, 0, 0, 1), net.IPv4(10, 0, 0, 2),
			1001, 80, []byte("pkt1"),
		)),
		buildEthernetFrame(etherTypeIPv4, buildIPv4TCPPacket(
			net.IPv4(10, 0, 0, 1), net.IPv4(10, 0, 0, 2),
			1002, 80, []byte("pkt2"),
		)),
		buildEthernetFrame(etherTypeIPv4, buildIPv4TCPPacket(
			net.IPv4(10, 0, 0, 1), net.IPv4(10, 0, 0, 2),
			1003, 80, []byte("pkt3"),
		)),
	}
	// Timestamps: baseSec, baseSec+1, baseSec+2, baseSec+3
	pcapData := buildTestPcap(pcapMagicLE, binary.LittleEndian, baseSec, frames)
	path := writeTempFile(t, "filter_time.pcap", pcapData)

	// Select packets at baseSec+1 and baseSec+2 (TimeStart inclusive, TimeEnd exclusive).
	start := time.Unix(int64(baseSec+1), 0)
	end := time.Unix(int64(baseSec+3), 0)

	pkts, err := ReadPackets(path, &Filter{TimeStart: start, TimeEnd: end})
	if err != nil {
		t.Fatalf("ReadPackets: %v", err)
	}
	if len(pkts) != 2 {
		t.Fatalf("expected 2 packets in time range, got %d", len(pkts))
	}
	// Verify first returned packet is baseSec+1.
	wantNS := int64(baseSec+1) * 1e9
	if pkts[0].TimestampNS != wantNS {
		t.Errorf("first packet timestamp: got %d, want %d", pkts[0].TimestampNS, wantNS)
	}
}

// ---------------------------------------------------------------------------
// Tests: Combined filter (port + protocol + time)
// ---------------------------------------------------------------------------

func TestFilter_Combined(t *testing.T) {
	baseSec := uint32(1700000000)
	frames := [][]byte{
		// pkt0: TCP port 80 at baseSec
		buildEthernetFrame(etherTypeIPv4, buildIPv4TCPPacket(
			net.IPv4(10, 0, 0, 1), net.IPv4(10, 0, 0, 2),
			1000, 80, []byte("a"),
		)),
		// pkt1: UDP port 53 at baseSec+1
		buildEthernetFrame(etherTypeIPv4, buildIPv4UDPPacket(
			net.IPv4(10, 0, 0, 1), net.IPv4(10, 0, 0, 3),
			2000, 53, []byte("b"),
		)),
		// pkt2: TCP port 80 at baseSec+2
		buildEthernetFrame(etherTypeIPv4, buildIPv4TCPPacket(
			net.IPv4(10, 0, 0, 1), net.IPv4(10, 0, 0, 2),
			3000, 80, []byte("c"),
		)),
	}
	pcapData := buildTestPcap(pcapMagicLE, binary.LittleEndian, baseSec, frames)
	path := writeTempFile(t, "filter_combined.pcap", pcapData)

	// Filter: TCP + port 80 + after baseSec+1
	pkts, err := ReadPackets(path, &Filter{
		Port:      80,
		Protocol:  "TCP",
		TimeStart: time.Unix(int64(baseSec+1), 0),
	})
	if err != nil {
		t.Fatalf("ReadPackets: %v", err)
	}
	// Only pkt2 should match.
	if len(pkts) != 1 {
		t.Fatalf("expected 1 packet, got %d", len(pkts))
	}
	if string(pkts[0].Payload) != "c" {
		t.Errorf("expected payload 'c', got %q", pkts[0].Payload)
	}
}

// ---------------------------------------------------------------------------
// Tests: Nanosecond resolution PCAP
// ---------------------------------------------------------------------------

func TestReadPackets_NanosecondResolution(t *testing.T) {
	ip := buildIPv4TCPPacket(
		net.IPv4(10, 0, 0, 1), net.IPv4(10, 0, 0, 2),
		12345, 80, []byte("ns"),
	)
	frame := buildEthernetFrame(etherTypeIPv4, ip)

	// Build PCAP with ns-resolution magic.
	var data []byte
	data = append(data, buildPcapGlobalHeader(pcapMagicNsLE, binary.LittleEndian, linkTypeEthernet)...)
	hdr := buildPcapPacketHeader(1700000000, 123456789, uint32(len(frame)), uint32(len(frame)), binary.LittleEndian)
	data = append(data, hdr...)
	data = append(data, frame...)

	path := writeTempFile(t, "test_ns.pcap", data)
	pkts, err := ReadPackets(path, nil)
	if err != nil {
		t.Fatalf("ReadPackets: %v", err)
	}
	if len(pkts) != 1 {
		t.Fatalf("expected 1 packet, got %d", len(pkts))
	}
	// Nanosecond field should be preserved exactly.
	wantNS := int64(1700000000)*1e9 + 123456789
	if pkts[0].TimestampNS != wantNS {
		t.Errorf("ns timestamp: got %d, want %d", pkts[0].TimestampNS, wantNS)
	}
}

// ---------------------------------------------------------------------------
// Tests: PCAPNG format
// ---------------------------------------------------------------------------

// buildPcapngFile creates a minimal PCAPNG file with SHB + IDB + EPBs.
func buildPcapngFile(frames [][]byte, baseSec uint32) []byte {
	bo := binary.LittleEndian
	var data []byte

	// --- SHB ---
	// body: BOM (4) + version_major (2) + version_minor (2) + section_length (8) = 16
	shbBody := make([]byte, 16)
	bo.PutUint32(shbBody[0:4], 0x1A2B3C4D) // byte-order magic
	bo.PutUint16(shbBody[4:6], 1)           // version major
	bo.PutUint16(shbBody[6:8], 0)           // version minor
	// section_length = -1 (unspecified)
	bo.PutUint32(shbBody[8:12], 0xFFFFFFFF)
	bo.PutUint32(shbBody[12:16], 0xFFFFFFFF)
	data = append(data, buildPcapngBlock(bo, pcapngSHBType, shbBody)...)

	// --- IDB ---
	// body: link_type (2) + reserved (2) + snap_len (4) = 8
	idbBody := make([]byte, 8)
	bo.PutUint16(idbBody[0:2], uint16(linkTypeEthernet))
	bo.PutUint32(idbBody[4:8], 65535) // snap_len
	data = append(data, buildPcapngBlock(bo, pcapngIDBType, idbBody)...)

	// --- EPBs ---
	for i, frame := range frames {
		ts := uint64(baseSec+uint32(i)) * 1_000_000 // microseconds
		tsHigh := uint32(ts >> 32)
		tsLow := uint32(ts & 0xFFFFFFFF)

		// EPB body: interface_id (4) + ts_high (4) + ts_low (4) + cap_len (4) + orig_len (4) + data + padding
		capLen := uint32(len(frame))
		padded := (capLen + 3) & ^uint32(3) // pad to 4-byte boundary
		epbBody := make([]byte, 20+padded)
		bo.PutUint32(epbBody[0:4], 0)        // interface ID
		bo.PutUint32(epbBody[4:8], tsHigh)
		bo.PutUint32(epbBody[8:12], tsLow)
		bo.PutUint32(epbBody[12:16], capLen)
		bo.PutUint32(epbBody[16:20], capLen)  // orig len
		copy(epbBody[20:], frame)
		data = append(data, buildPcapngBlock(bo, pcapngEPBType, epbBody)...)
	}

	return data
}

// buildPcapngBlock creates a PCAPNG block: type(4) + total_len(4) + body + total_len(4).
func buildPcapngBlock(bo binary.ByteOrder, blockType uint32, body []byte) []byte {
	totalLen := uint32(12 + len(body))
	buf := make([]byte, totalLen)
	bo.PutUint32(buf[0:4], blockType)
	bo.PutUint32(buf[4:8], totalLen)
	copy(buf[8:], body)
	bo.PutUint32(buf[totalLen-4:], totalLen)
	return buf
}

func TestReadPackets_Pcapng(t *testing.T) {
	frames := [][]byte{
		buildEthernetFrame(etherTypeIPv4, buildIPv4TCPPacket(
			net.IPv4(192, 168, 1, 1), net.IPv4(192, 168, 1, 2),
			5000, 8443, []byte("pcapng-payload"),
		)),
		buildEthernetFrame(etherTypeIPv4, buildIPv4UDPPacket(
			net.IPv4(192, 168, 1, 1), net.IPv4(192, 168, 1, 3),
			6000, 53, []byte("dns"),
		)),
	}
	pcapngData := buildPcapngFile(frames, 1700000000)
	path := writeTempFile(t, "test.pcapng", pcapngData)

	pkts, err := ReadPackets(path, nil)
	if err != nil {
		t.Fatalf("ReadPackets: %v", err)
	}
	if len(pkts) != 2 {
		t.Fatalf("expected 2 packets, got %d", len(pkts))
	}
	if pkts[0].DstPort != 8443 {
		t.Errorf("pkt0 dst port: got %d, want 8443", pkts[0].DstPort)
	}
	if pkts[1].Protocol != "UDP" {
		t.Errorf("pkt1 protocol: got %s, want UDP", pkts[1].Protocol)
	}
}

func TestReadPackets_Pcapng_FilterByPort(t *testing.T) {
	frames := [][]byte{
		buildEthernetFrame(etherTypeIPv4, buildIPv4TCPPacket(
			net.IPv4(10, 0, 0, 1), net.IPv4(10, 0, 0, 2),
			1234, 80, []byte("http"),
		)),
		buildEthernetFrame(etherTypeIPv4, buildIPv4TCPPacket(
			net.IPv4(10, 0, 0, 1), net.IPv4(10, 0, 0, 3),
			1235, 443, []byte("https"),
		)),
	}
	pcapngData := buildPcapngFile(frames, 1700000000)
	path := writeTempFile(t, "pcapng_filter.pcapng", pcapngData)

	pkts, err := ReadPackets(path, &Filter{Port: 443})
	if err != nil {
		t.Fatalf("ReadPackets: %v", err)
	}
	if len(pkts) != 1 {
		t.Fatalf("expected 1 packet, got %d", len(pkts))
	}
	if pkts[0].DstPort != 443 {
		t.Errorf("expected port 443, got %d", pkts[0].DstPort)
	}
}

// ---------------------------------------------------------------------------
// Tests: Error cases
// ---------------------------------------------------------------------------

func TestReadPackets_UnknownMagic(t *testing.T) {
	data := []byte{0xDE, 0xAD, 0xBE, 0xEF, 0, 0, 0, 0}
	path := writeTempFile(t, "bad_magic.pcap", data)
	_, err := ReadPackets(path, nil)
	if err == nil {
		t.Fatal("expected error for unknown magic")
	}
}

func TestReadPackets_UnsupportedLinkType(t *testing.T) {
	data := buildPcapGlobalHeader(pcapMagicLE, binary.LittleEndian, 113) // Linux cooked capture
	path := writeTempFile(t, "bad_link.pcap", data)
	_, err := ReadPackets(path, nil)
	if err == nil {
		t.Fatal("expected error for unsupported link type")
	}
}

func TestReadPackets_FileNotFound(t *testing.T) {
	_, err := ReadPackets("/nonexistent/path/file.pcap", nil)
	if err == nil {
		t.Fatal("expected error for missing file")
	}
}

func TestReadPackets_EmptyFile(t *testing.T) {
	path := writeTempFile(t, "empty.pcap", []byte{})
	_, err := ReadPackets(path, nil)
	if err == nil {
		t.Fatal("expected error for empty file")
	}
}

// ---------------------------------------------------------------------------
// Tests: Packet.Time() helper
// ---------------------------------------------------------------------------

func TestPacket_Time(t *testing.T) {
	ts := time.Date(2024, 1, 15, 12, 0, 0, 0, time.UTC)
	pkt := Packet{TimestampNS: ts.UnixNano()}
	got := pkt.Time()
	if !got.Equal(ts) {
		t.Errorf("Time(): got %v, want %v", got, ts)
	}
}

// ---------------------------------------------------------------------------
// Tests: Filter.matches
// ---------------------------------------------------------------------------

func TestFilter_Matches(t *testing.T) {
	base := Packet{
		TimestampNS: time.Date(2024, 6, 15, 12, 0, 0, 0, time.UTC).UnixNano(),
		SrcIP:       net.IPv4(10, 0, 0, 1),
		DstIP:       net.IPv4(10, 0, 0, 2),
		SrcPort:     5000,
		DstPort:     443,
		Protocol:    "TCP",
	}

	tests := []struct {
		name   string
		filter *Filter
		want   bool
	}{
		{"nil filter", nil, true},
		{"empty filter", &Filter{}, true},
		{"port match dst", &Filter{Port: 443}, true},
		{"port match src", &Filter{Port: 5000}, true},
		{"port no match", &Filter{Port: 80}, false},
		{"protocol match", &Filter{Protocol: "TCP"}, true},
		{"protocol no match", &Filter{Protocol: "UDP"}, false},
		{"time in range", &Filter{
			TimeStart: time.Date(2024, 6, 15, 0, 0, 0, 0, time.UTC),
			TimeEnd:   time.Date(2024, 6, 16, 0, 0, 0, 0, time.UTC),
		}, true},
		{"time before start", &Filter{
			TimeStart: time.Date(2024, 6, 15, 13, 0, 0, 0, time.UTC),
		}, false},
		{"time at end (exclusive)", &Filter{
			TimeEnd: time.Date(2024, 6, 15, 12, 0, 0, 0, time.UTC),
		}, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := tt.filter.matches(&base)
			if got != tt.want {
				t.Errorf("matches: got %v, want %v", got, tt.want)
			}
		})
	}
}

// ---------------------------------------------------------------------------
// Tests: Multiple packets, verify ordering and payload integrity
// ---------------------------------------------------------------------------

func TestReadPackets_MultiplePackets_PayloadIntegrity(t *testing.T) {
	payloads := []string{"alpha", "bravo", "charlie", "delta"}
	var frames [][]byte
	for i, p := range payloads {
		ip := buildIPv4TCPPacket(
			net.IPv4(10, 0, 0, 1), net.IPv4(10, 0, 0, 2),
			uint16(10000+i), 8080, []byte(p),
		)
		frames = append(frames, buildEthernetFrame(etherTypeIPv4, ip))
	}
	pcapData := buildTestPcap(pcapMagicLE, binary.LittleEndian, 1700000000, frames)
	path := writeTempFile(t, "multi.pcap", pcapData)

	pkts, err := ReadPackets(path, nil)
	if err != nil {
		t.Fatalf("ReadPackets: %v", err)
	}
	if len(pkts) != len(payloads) {
		t.Fatalf("expected %d packets, got %d", len(payloads), len(pkts))
	}
	for i, want := range payloads {
		got := string(pkts[i].Payload)
		if got != want {
			t.Errorf("packet %d payload: got %q, want %q", i, got, want)
		}
	}
}

// ---------------------------------------------------------------------------
// Tests: Jumbo frames (payload > 1500 bytes)
// ---------------------------------------------------------------------------

func TestReadPackets_JumboFrame(t *testing.T) {
	// 9000-byte payload simulates a jumbo frame.
	payload := make([]byte, 9000)
	for i := range payload {
		payload[i] = byte(i % 256)
	}
	ip := buildIPv4TCPPacket(
		net.IPv4(10, 0, 0, 1), net.IPv4(10, 0, 0, 2),
		5000, 80, payload,
	)
	frame := buildEthernetFrame(etherTypeIPv4, ip)
	pcapData := buildTestPcap(pcapMagicLE, binary.LittleEndian, 1700000000, [][]byte{frame})
	path := writeTempFile(t, "jumbo.pcap", pcapData)

	pkts, err := ReadPackets(path, nil)
	if err != nil {
		t.Fatalf("ReadPackets: %v", err)
	}
	if len(pkts) != 1 {
		t.Fatalf("expected 1 packet, got %d", len(pkts))
	}
	if len(pkts[0].Payload) != 9000 {
		t.Errorf("jumbo payload: got %d bytes, want 9000", len(pkts[0].Payload))
	}
	// Spot-check payload integrity.
	if pkts[0].Payload[0] != 0 || pkts[0].Payload[255] != 255 || pkts[0].Payload[256] != 0 {
		t.Error("jumbo payload data corrupted")
	}
}

// ---------------------------------------------------------------------------
// Tests: VLAN-tagged packets in full PCAP roundtrip
// ---------------------------------------------------------------------------

func TestReadPackets_VLANTaggedInPcap(t *testing.T) {
	ip := buildIPv4TCPPacket(
		net.IPv4(10, 0, 0, 1), net.IPv4(10, 0, 0, 2),
		4000, 502, []byte("modbus"), // Modbus TCP on port 502
	)
	frame := buildVLANFrame(42, etherTypeIPv4, ip)
	pcapData := buildTestPcap(pcapMagicLE, binary.LittleEndian, 1700000000, [][]byte{frame})
	path := writeTempFile(t, "vlan.pcap", pcapData)

	pkts, err := ReadPackets(path, &Filter{Port: 502})
	if err != nil {
		t.Fatalf("ReadPackets: %v", err)
	}
	if len(pkts) != 1 {
		t.Fatalf("expected 1 VLAN packet, got %d", len(pkts))
	}
	if string(pkts[0].Payload) != "modbus" {
		t.Errorf("payload: got %q", pkts[0].Payload)
	}
}
