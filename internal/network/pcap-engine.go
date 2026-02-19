// Package network provides pure-Go PCAP/PCAPNG file reading and packet extraction.
// No CGo or libpcap dependency — parses the binary wire formats directly.
package network

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"time"
)

// ---------------------------------------------------------------------------
// Packet: the unified output record
// ---------------------------------------------------------------------------

// Packet represents a single extracted network packet.
type Packet struct {
	TimestampNS int64    // nanoseconds since Unix epoch
	SrcIP       net.IP   // source IP (v4 or v6)
	DstIP       net.IP   // destination IP (v4 or v6)
	SrcPort     uint16   // source transport port
	DstPort     uint16   // destination transport port
	Payload     []byte   // application-layer payload
	Protocol    string   // "TCP" or "UDP"
}

// Time returns the packet timestamp as a time.Time.
func (p *Packet) Time() time.Time {
	return time.Unix(0, p.TimestampNS).UTC()
}

// ---------------------------------------------------------------------------
// Filter: optional packet filter criteria
// ---------------------------------------------------------------------------

// Filter specifies optional criteria for packet selection.
// Zero-valued fields are treated as "match all".
type Filter struct {
	Port      uint16    // match either src or dst port (0 = any)
	Protocol  string    // "TCP", "UDP", or "" (any)
	TimeStart time.Time // inclusive lower bound (zero = unbounded)
	TimeEnd   time.Time // exclusive upper bound (zero = unbounded)
}

// matches reports whether p satisfies f.
func (f *Filter) matches(p *Packet) bool {
	if f == nil {
		return true
	}
	if f.Port != 0 && p.SrcPort != f.Port && p.DstPort != f.Port {
		return false
	}
	if f.Protocol != "" && p.Protocol != f.Protocol {
		return false
	}
	if !f.TimeStart.IsZero() && p.TimestampNS < f.TimeStart.UnixNano() {
		return false
	}
	if !f.TimeEnd.IsZero() && p.TimestampNS >= f.TimeEnd.UnixNano() {
		return false
	}
	return true
}

// ---------------------------------------------------------------------------
// Magic numbers and constants
// ---------------------------------------------------------------------------

const (
	pcapMagicLE   uint32 = 0xa1b2c3d4 // PCAP little-endian microsecond
	pcapMagicBE   uint32 = 0xd4c3b2a1 // PCAP big-endian microsecond
	pcapMagicNsLE uint32 = 0xa1b23c4d // PCAP little-endian nanosecond
	pcapMagicNsBE uint32 = 0x4d3cb2a1 // PCAP big-endian nanosecond
	pcapngMagic   uint32 = 0x0a0d0d0a // PCAPNG Section Header Block type

	linkTypeEthernet uint32 = 1

	etherTypeIPv4 uint16 = 0x0800
	etherTypeIPv6 uint16 = 0x86DD
	etherTypeVLAN uint16 = 0x8100

	ipProtoTCP uint8 = 6
	ipProtoUDP uint8 = 17
)

// Sentinel errors.
var (
	ErrUnknownMagic   = errors.New("pcap: unknown magic number")
	ErrUnsupportedLink = errors.New("pcap: unsupported link-layer type (only Ethernet supported)")
	ErrTruncated       = errors.New("pcap: truncated data")
	ErrShortPacket     = errors.New("pcap: packet data shorter than capture length")
)

// ---------------------------------------------------------------------------
// ReadPackets: high-level entry point
// ---------------------------------------------------------------------------

// ReadPackets opens a PCAP or PCAPNG file at path, reads all packets,
// applies the optional filter, and returns the matching packets.
// Passing a nil filter returns every packet that can be decoded.
func ReadPackets(path string, filter *Filter) ([]Packet, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	// Read the first 4 bytes to distinguish PCAP from PCAPNG.
	var magic uint32
	if err := binary.Read(f, binary.LittleEndian, &magic); err != nil {
		return nil, fmt.Errorf("pcap: reading magic: %w", err)
	}
	// Seek back to the start so format-specific readers see the full header.
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}

	switch magic {
	case pcapMagicLE, pcapMagicBE, pcapMagicNsLE, pcapMagicNsBE:
		return readPcap(f, filter)
	case pcapngMagic:
		return readPcapng(f, filter)
	default:
		return nil, ErrUnknownMagic
	}
}

// ---------------------------------------------------------------------------
// Classic PCAP reader
// ---------------------------------------------------------------------------

// pcapGlobalHeader is the 24-byte global header in a PCAP file.
type pcapGlobalHeader struct {
	MagicNumber  uint32
	VersionMajor uint16
	VersionMinor uint16
	ThisZone     int32
	SigFigs      uint32
	SnapLen      uint32
	LinkType     uint32
}

// pcapPacketHeader is the 16-byte per-packet header in a PCAP file.
type pcapPacketHeader struct {
	TsSec   uint32
	TsUsec  uint32 // microseconds or nanoseconds depending on magic
	CapLen  uint32
	OrigLen uint32
}

func readPcap(r io.ReadSeeker, filter *Filter) ([]Packet, error) {
	// Determine endianness from magic.
	var magicBuf [4]byte
	if _, err := io.ReadFull(r, magicBuf[:]); err != nil {
		return nil, fmt.Errorf("pcap: reading magic: %w", err)
	}
	if _, err := r.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}

	magic := binary.LittleEndian.Uint32(magicBuf[:])
	var byteOrder binary.ByteOrder
	var nsResolution bool

	switch magic {
	case pcapMagicLE:
		byteOrder = binary.LittleEndian
	case pcapMagicBE:
		byteOrder = binary.BigEndian
	case pcapMagicNsLE:
		byteOrder = binary.LittleEndian
		nsResolution = true
	case pcapMagicNsBE:
		byteOrder = binary.BigEndian
		nsResolution = true
	default:
		return nil, ErrUnknownMagic
	}

	// Read global header.
	var gh pcapGlobalHeader
	if err := binary.Read(r, byteOrder, &gh); err != nil {
		return nil, fmt.Errorf("pcap: reading global header: %w", err)
	}
	if gh.LinkType != linkTypeEthernet {
		return nil, fmt.Errorf("%w: got %d", ErrUnsupportedLink, gh.LinkType)
	}

	var packets []Packet

	for {
		var ph pcapPacketHeader
		if err := binary.Read(r, byteOrder, &ph); err != nil {
			if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
				break
			}
			return packets, fmt.Errorf("pcap: reading packet header: %w", err)
		}

		// Guard against unreasonable capture lengths (OOM protection).
		if ph.CapLen > 1<<24 { // 16 MiB — well above jumbo frame
			return packets, fmt.Errorf("%w: caplen %d", ErrTruncated, ph.CapLen)
		}

		data := make([]byte, ph.CapLen)
		if _, err := io.ReadFull(r, data); err != nil {
			if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
				break
			}
			return packets, fmt.Errorf("pcap: reading packet data: %w", err)
		}

		// Compute timestamp in nanoseconds.
		var tsNS int64
		if nsResolution {
			tsNS = int64(ph.TsSec)*1e9 + int64(ph.TsUsec)
		} else {
			tsNS = int64(ph.TsSec)*1e9 + int64(ph.TsUsec)*1000
		}

		pkt, ok := parseEthernet(data, tsNS)
		if !ok {
			continue
		}
		if filter.matches(&pkt) {
			packets = append(packets, pkt)
		}
	}

	return packets, nil
}

// ---------------------------------------------------------------------------
// PCAPNG reader (simplified: SHB + IDB + EPB)
// ---------------------------------------------------------------------------

// pcapng block types.
const (
	pcapngSHBType uint32 = 0x0a0d0d0a // Section Header Block
	pcapngIDBType uint32 = 0x00000001 // Interface Description Block
	pcapngEPBType uint32 = 0x00000006 // Enhanced Packet Block
)

func readPcapng(r io.ReadSeeker, filter *Filter) ([]Packet, error) {
	// PCAPNG is a sequence of blocks. Each block starts with:
	//   block_type  (4 bytes)
	//   block_total_length (4 bytes)
	//   ... body ...
	//   block_total_length (4 bytes, repeated)
	//
	// The SHB contains a byte-order magic (0x1A2B3C4D) that determines
	// the endianness of the entire section.

	var byteOrder binary.ByteOrder
	linkTypes := make(map[uint32]uint16) // interface index → link type
	var packets []Packet

	for {
		// Read block type + length.
		var blockType uint32
		var blockLen uint32

		// First block: we don't know endianness yet, so try LE.
		if byteOrder == nil {
			if err := binary.Read(r, binary.LittleEndian, &blockType); err != nil {
				if errors.Is(err, io.EOF) {
					break
				}
				return packets, err
			}
			if err := binary.Read(r, binary.LittleEndian, &blockLen); err != nil {
				return packets, err
			}
		} else {
			if err := binary.Read(r, byteOrder, &blockType); err != nil {
				if errors.Is(err, io.EOF) {
					break
				}
				return packets, err
			}
			if err := binary.Read(r, byteOrder, &blockLen); err != nil {
				return packets, err
			}
		}

		// Block body length = blockLen - 12 (type + len + trailing len).
		if blockLen < 12 {
			return packets, fmt.Errorf("pcapng: invalid block length %d", blockLen)
		}
		bodyLen := blockLen - 12
		body := make([]byte, bodyLen)
		if _, err := io.ReadFull(r, body); err != nil {
			if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
				break
			}
			return packets, err
		}

		// Skip trailing block length.
		var trailingLen uint32
		if byteOrder == nil {
			if err := binary.Read(r, binary.LittleEndian, &trailingLen); err != nil {
				if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
					break
				}
				return packets, err
			}
		} else {
			if err := binary.Read(r, byteOrder, &trailingLen); err != nil {
				if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
					break
				}
				return packets, err
			}
		}

		switch blockType {
		case pcapngSHBType:
			// SHB body starts with byte-order magic.
			if len(body) < 4 {
				return packets, ErrTruncated
			}
			bom := binary.LittleEndian.Uint32(body[:4])
			if bom == 0x1A2B3C4D {
				byteOrder = binary.LittleEndian
			} else {
				byteOrder = binary.BigEndian
			}

		case pcapngIDBType:
			if byteOrder == nil || len(body) < 2 {
				continue
			}
			lt := byteOrder.Uint16(body[:2])
			ifIdx := uint32(len(linkTypes))
			linkTypes[ifIdx] = lt

		case pcapngEPBType:
			if byteOrder == nil || len(body) < 20 {
				continue
			}
			ifIdx := byteOrder.Uint32(body[0:4])
			tsHigh := byteOrder.Uint32(body[4:8])
			tsLow := byteOrder.Uint32(body[8:12])
			capLen := byteOrder.Uint32(body[12:16])
			// origLen at body[16:20], not needed.

			lt, ok := linkTypes[ifIdx]
			if !ok || lt != uint16(linkTypeEthernet) {
				continue
			}

			if uint32(len(body)) < 20+capLen {
				continue // truncated
			}
			pktData := body[20 : 20+capLen]

			// Timestamp: 64-bit counter in interface time units (default: microseconds).
			ts64 := (uint64(tsHigh) << 32) | uint64(tsLow)
			tsNS := int64(ts64) * 1000 // microseconds → nanoseconds

			pkt, parsed := parseEthernet(pktData, tsNS)
			if !parsed {
				continue
			}
			if filter.matches(&pkt) {
				packets = append(packets, pkt)
			}
		default:
			// Skip unknown block types (already consumed body + trailing len).
		}
	}

	return packets, nil
}

// ---------------------------------------------------------------------------
// Protocol parsers
// ---------------------------------------------------------------------------

// parseEthernet decodes an Ethernet frame and returns a Packet.
// Returns false if the frame cannot be decoded into a supported IP/transport packet.
func parseEthernet(data []byte, tsNS int64) (Packet, bool) {
	// Minimum Ethernet header: 14 bytes (6 dst + 6 src + 2 EtherType).
	if len(data) < 14 {
		return Packet{}, false
	}

	offset := 12
	etherType := binary.BigEndian.Uint16(data[offset : offset+2])
	offset += 2

	// Handle 802.1Q VLAN tag(s) — may be nested (QinQ).
	for etherType == etherTypeVLAN {
		if offset+4 > len(data) {
			return Packet{}, false
		}
		// Skip 2-byte TCI, read next EtherType.
		etherType = binary.BigEndian.Uint16(data[offset+2 : offset+4])
		offset += 4
	}

	payload := data[offset:]

	switch etherType {
	case etherTypeIPv4:
		return parseIPv4(payload, tsNS)
	case etherTypeIPv6:
		return parseIPv6(payload, tsNS)
	default:
		return Packet{}, false
	}
}

// parseIPv4 decodes an IPv4 packet.
func parseIPv4(data []byte, tsNS int64) (Packet, bool) {
	if len(data) < 20 {
		return Packet{}, false
	}

	ihl := int(data[0]&0x0F) * 4
	if ihl < 20 || ihl > len(data) {
		return Packet{}, false
	}

	proto := data[9]
	srcIP := make(net.IP, 4)
	copy(srcIP, data[12:16])
	dstIP := make(net.IP, 4)
	copy(dstIP, data[16:20])

	return parseTransport(data[ihl:], proto, srcIP, dstIP, tsNS)
}

// parseIPv6 decodes an IPv6 packet. Does not follow extension headers
// beyond the first Next Header field — sufficient for TCP/UDP directly
// following the fixed header.
func parseIPv6(data []byte, tsNS int64) (Packet, bool) {
	if len(data) < 40 {
		return Packet{}, false
	}

	nextHeader := data[6]
	srcIP := make(net.IP, 16)
	copy(srcIP, data[8:24])
	dstIP := make(net.IP, 16)
	copy(dstIP, data[24:40])

	return parseTransport(data[40:], nextHeader, srcIP, dstIP, tsNS)
}

// parseTransport decodes TCP or UDP and returns a Packet.
func parseTransport(data []byte, proto uint8, srcIP, dstIP net.IP, tsNS int64) (Packet, bool) {
	switch proto {
	case ipProtoTCP:
		if len(data) < 20 {
			return Packet{}, false
		}
		srcPort := binary.BigEndian.Uint16(data[0:2])
		dstPort := binary.BigEndian.Uint16(data[2:4])
		dataOffset := int(data[12]>>4) * 4
		if dataOffset < 20 || dataOffset > len(data) {
			dataOffset = len(data) // no payload accessible
		}
		var payload []byte
		if dataOffset < len(data) {
			payload = data[dataOffset:]
		}
		return Packet{
			TimestampNS: tsNS,
			SrcIP:       srcIP,
			DstIP:       dstIP,
			SrcPort:     srcPort,
			DstPort:     dstPort,
			Payload:     payload,
			Protocol:    "TCP",
		}, true

	case ipProtoUDP:
		if len(data) < 8 {
			return Packet{}, false
		}
		srcPort := binary.BigEndian.Uint16(data[0:2])
		dstPort := binary.BigEndian.Uint16(data[2:4])
		// UDP header is always 8 bytes.
		var payload []byte
		if len(data) > 8 {
			payload = data[8:]
		}
		return Packet{
			TimestampNS: tsNS,
			SrcIP:       srcIP,
			DstIP:       dstIP,
			SrcPort:     srcPort,
			DstPort:     dstPort,
			Payload:     payload,
			Protocol:    "UDP",
		}, true

	default:
		return Packet{}, false
	}
}
