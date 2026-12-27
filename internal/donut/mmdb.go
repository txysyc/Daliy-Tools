package donut

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"net"
	"os"
	"path/filepath"
	"sync"

	"dailytools/internal/appdata"
)

var (
	mmdbMetaMarker = []byte("\xab\xcd\xefMaxMind.com")

	localGeoIPMu   sync.Mutex
	localGeoIPInst *LocalGeoIP
	localGeoIPInit bool
)

// MMDBReader is a pure-Go, zero-dependency read-only MaxMind DB (.mmdb) reader.
type MMDBReader struct {
	data             []byte
	nodeCount        uint32
	recordSize       uint16
	ipVersion        uint16
	databaseType     string
	nodeByteSize     uint32
	treeSize         uint32
	dataSectionStart uint32
	ipv4StartNode    uint32
}

// OpenMMDB reads and parses a .mmdb file into memory.
func OpenMMDB(path string) (*MMDBReader, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if len(data) < len(mmdbMetaMarker) {
		return nil, errors.New("mmdb file too small")
	}

	// Metadata marker is guaranteed to be within the last 128 KiB per MaxMind spec.
	searchStart := len(data) - 128*1024
	if searchStart < 0 {
		searchStart = 0
	}
	idx := bytes.LastIndex(data[searchStart:], mmdbMetaMarker)
	if idx < 0 {
		return nil, errors.New("mmdb metadata marker not found")
	}
	metaStart := uint32(searchStart + idx + len(mmdbMetaMarker))

	r := &MMDBReader{data: data}
	metaVal, _, err := r.decode(metaStart, metaStart, 0)
	if err != nil {
		return nil, fmt.Errorf("mmdb metadata decode: %w", err)
	}
	meta, ok := metaVal.(map[string]any)
	if !ok {
		return nil, errors.New("mmdb metadata is not a map")
	}

	r.nodeCount = uint32(asUint64(meta["node_count"]))
	r.recordSize = uint16(asUint64(meta["record_size"]))
	r.ipVersion = uint16(asUint64(meta["ip_version"]))
	if dt, ok := meta["database_type"].(string); ok {
		r.databaseType = dt
	}

	if r.nodeCount == 0 {
		return nil, errors.New("mmdb node_count is 0")
	}
	if r.recordSize != 24 && r.recordSize != 28 && r.recordSize != 32 {
		return nil, fmt.Errorf("unsupported mmdb record_size: %d", r.recordSize)
	}
	if r.ipVersion != 4 && r.ipVersion != 6 {
		return nil, fmt.Errorf("unsupported mmdb ip_version: %d", r.ipVersion)
	}

	r.nodeByteSize = (uint32(r.recordSize) * 2) / 8
	r.treeSize = r.nodeCount * r.nodeByteSize
	r.dataSectionStart = r.treeSize + 16
	if uint64(r.dataSectionStart) > uint64(metaStart) {
		return nil, errors.New("mmdb search tree overlaps metadata")
	}

	// Precompute the IPv4 subtree root inside IPv6 databases (96 zero bits).
	if r.ipVersion == 6 {
		var node uint32
		for range 96 {
			if node >= r.nodeCount {
				break
			}
			next, err := r.readNode(node, 0)
			if err != nil {
				return nil, err
			}
			node = next
		}
		r.ipv4StartNode = node
	}

	return r, nil
}

// DatabaseType returns the database_type field from MMDB metadata.
func (r *MMDBReader) DatabaseType() string {
	return r.databaseType
}

// Lookup looks up an IP address and returns its decoded record map.
func (r *MMDBReader) Lookup(ip net.IP) (map[string]any, bool, error) {
	if r == nil || ip == nil {
		return nil, false, nil
	}

	var node uint32
	var bits []byte
	if v4 := ip.To4(); v4 != nil {
		bits = v4
		if r.ipVersion == 6 {
			node = r.ipv4StartNode
		}
	} else {
		if r.ipVersion == 4 {
			return nil, false, nil
		}
		bits = ip.To16()
		if bits == nil {
			return nil, false, nil
		}
	}

	for _, b := range bits {
		if node >= r.nodeCount {
			break
		}
		for shift := 7; shift >= 0; shift-- {
			if node >= r.nodeCount {
				break
			}
			bit := (b >> uint(shift)) & 1
			next, err := r.readNode(node, bit)
			if err != nil {
				return nil, false, err
			}
			node = next
		}
	}

	if node == r.nodeCount {
		return nil, false, nil
	}
	if node < r.nodeCount {
		return nil, false, errors.New("mmdb lookup ended inside search tree")
	}

	// Per MaxMind DB spec, data offset relative to file start is (record - node_count) + tree_size
	// (equivalent to (record - node_count - 16) + dataSectionStart).
	dataOff := (node - r.nodeCount) + r.treeSize
	if uint64(dataOff) >= uint64(len(r.data)) {
		return nil, false, fmt.Errorf("mmdb data offset out of range: %d", dataOff)
	}
	val, _, err := r.decode(dataOff, r.dataSectionStart, 0)
	if err != nil {
		return nil, false, err
	}
	if val == nil {
		return nil, false, nil
	}
	m, ok := val.(map[string]any)
	if !ok {
		return nil, false, fmt.Errorf("mmdb record is %T, expected map", val)
	}
	return m, true, nil
}

func (r *MMDBReader) readNode(node uint32, bit byte) (uint32, error) {
	off := uint64(node) * uint64(r.nodeByteSize)
	if off+uint64(r.nodeByteSize) > uint64(r.treeSize) {
		return 0, fmt.Errorf("mmdb node %d out of bounds", node)
	}
	b := r.data[off : off+uint64(r.nodeByteSize)]
	switch r.recordSize {
	case 24:
		if bit == 0 {
			return uint32(b[0])<<16 | uint32(b[1])<<8 | uint32(b[2]), nil
		}
		return uint32(b[3])<<16 | uint32(b[4])<<8 | uint32(b[5]), nil
	case 28:
		if bit == 0 {
			return uint32(b[3]&0xF0)<<20 | uint32(b[0])<<16 | uint32(b[1])<<8 | uint32(b[2]), nil
		}
		return uint32(b[3]&0x0F)<<24 | uint32(b[4])<<16 | uint32(b[5])<<8 | uint32(b[6]), nil
	case 32:
		if bit == 0 {
			return binary.BigEndian.Uint32(b[0:4]), nil
		}
		return binary.BigEndian.Uint32(b[4:8]), nil
	default:
		return 0, fmt.Errorf("unsupported record size %d", r.recordSize)
	}
}

func (r *MMDBReader) decode(off, base uint32, depth int) (any, uint32, error) {
	if depth > 32 {
		return nil, 0, errors.New("mmdb max recursion depth exceeded")
	}
	if uint64(off) >= uint64(len(r.data)) {
		return nil, 0, errors.New("mmdb offset out of range")
	}
	ctrl := r.data[off]
	typ := int(ctrl >> 5)

	// Type 1: Pointer
	if typ == 1 {
		ptrSize := (ctrl >> 3) & 0x3
		baseVal := uint32(ctrl & 0x7)
		var ptr uint32
		var next uint32
		switch ptrSize {
		case 0:
			if uint64(off+2) > uint64(len(r.data)) {
				return nil, 0, errors.New("mmdb truncated pointer(0)")
			}
			ptr = (baseVal << 8) | uint32(r.data[off+1])
			next = off + 2
		case 1:
			if uint64(off+3) > uint64(len(r.data)) {
				return nil, 0, errors.New("mmdb truncated pointer(1)")
			}
			ptr = ((baseVal << 16) | uint32(r.data[off+1])<<8 | uint32(r.data[off+2])) + 2048
			next = off + 3
		case 2:
			if uint64(off+4) > uint64(len(r.data)) {
				return nil, 0, errors.New("mmdb truncated pointer(2)")
			}
			ptr = ((baseVal << 24) | uint32(r.data[off+1])<<16 | uint32(r.data[off+2])<<8 | uint32(r.data[off+3])) + 526336
			next = off + 4
		case 3:
			if uint64(off+5) > uint64(len(r.data)) {
				return nil, 0, errors.New("mmdb truncated pointer(3)")
			}
			ptr = binary.BigEndian.Uint32(r.data[off+1 : off+5])
			next = off + 5
		}
		target := uint64(base) + uint64(ptr)
		if target >= uint64(len(r.data)) {
			return nil, 0, fmt.Errorf("mmdb pointer target out of range: %d", target)
		}
		val, _, err := r.decode(uint32(target), base, depth+1)
		return val, next, err
	}

	cur := off + 1
	// Type 0: Extended type
	if typ == 0 {
		if uint64(cur) >= uint64(len(r.data)) {
			return nil, 0, errors.New("mmdb truncated extended type")
		}
		typ = int(r.data[cur]) + 7
		cur++
	}

	sizeVal := int(ctrl & 0x1F)
	// Type 14: Boolean stores value in size bits and consumes 0 payload bytes.
	if typ == 14 {
		return sizeVal != 0, cur, nil
	}

	var size uint32
	switch {
	case sizeVal < 29:
		size = uint32(sizeVal)
	case sizeVal == 29:
		if uint64(cur+1) > uint64(len(r.data)) {
			return nil, 0, errors.New("mmdb truncated size(29)")
		}
		size = 29 + uint32(r.data[cur])
		cur++
	case sizeVal == 30:
		if uint64(cur+2) > uint64(len(r.data)) {
			return nil, 0, errors.New("mmdb truncated size(30)")
		}
		size = 285 + uint32(binary.BigEndian.Uint16(r.data[cur:cur+2]))
		cur += 2
	case sizeVal == 31:
		if uint64(cur+3) > uint64(len(r.data)) {
			return nil, 0, errors.New("mmdb truncated size(31)")
		}
		size = 65821 + (uint32(r.data[cur])<<16 | uint32(r.data[cur+1])<<8 | uint32(r.data[cur+2]))
		cur += 3
	}

	switch typ {
	case 2: // UTF-8 string
		end := uint64(cur) + uint64(size)
		if end > uint64(len(r.data)) {
			return nil, 0, errors.New("mmdb truncated string")
		}
		return string(r.data[cur:end]), uint32(end), nil
	case 3: // double (float64)
		if size != 8 || uint64(cur)+8 > uint64(len(r.data)) {
			return nil, 0, errors.New("mmdb invalid float64")
		}
		bits := binary.BigEndian.Uint64(r.data[cur : cur+8])
		return math.Float64frombits(bits), cur + 8, nil
	case 4: // bytes
		end := uint64(cur) + uint64(size)
		if end > uint64(len(r.data)) {
			return nil, 0, errors.New("mmdb truncated bytes")
		}
		out := make([]byte, size)
		copy(out, r.data[cur:end])
		return out, uint32(end), nil
	case 5, 6, 9: // uint16, uint32, uint64
		end := uint64(cur) + uint64(size)
		if end > uint64(len(r.data)) || size > 8 {
			return nil, 0, errors.New("mmdb invalid uint")
		}
		var v uint64
		for _, b := range r.data[cur:end] {
			v = (v << 8) | uint64(b)
		}
		return v, uint32(end), nil
	case 7: // map
		m := make(map[string]any, size)
		for range size {
			kv, next, err := r.decode(cur, base, depth+1)
			if err != nil {
				return nil, 0, err
			}
			key, ok := kv.(string)
			if !ok {
				return nil, 0, fmt.Errorf("mmdb map key is %T, expected string", kv)
			}
			vv, next2, err := r.decode(next, base, depth+1)
			if err != nil {
				return nil, 0, err
			}
			m[key] = vv
			cur = next2
		}
		return m, cur, nil
	case 8: // int32
		end := uint64(cur) + uint64(size)
		if end > uint64(len(r.data)) || size > 4 {
			return nil, 0, errors.New("mmdb invalid int32")
		}
		var v uint32
		for _, b := range r.data[cur:end] {
			v = (v << 8) | uint32(b)
		}
		return int32(v), uint32(end), nil
	case 10: // uint128
		end := uint64(cur) + uint64(size)
		if end > uint64(len(r.data)) {
			return nil, 0, errors.New("mmdb truncated uint128")
		}
		return hex.EncodeToString(r.data[cur:end]), uint32(end), nil
	case 11: // array
		arr := make([]any, 0, size)
		for range size {
			elem, next, err := r.decode(cur, base, depth+1)
			if err != nil {
				return nil, 0, err
			}
			arr = append(arr, elem)
			cur = next
		}
		return arr, cur, nil
	case 15: // float32
		if size != 4 || uint64(cur)+4 > uint64(len(r.data)) {
			return nil, 0, errors.New("mmdb invalid float32")
		}
		bits := binary.BigEndian.Uint32(r.data[cur : cur+4])
		return math.Float32frombits(bits), cur + 4, nil
	default:
		return nil, 0, fmt.Errorf("unsupported mmdb data type: %d", typ)
	}
}

func asUint64(v any) uint64 {
	switch x := v.(type) {
	case uint64:
		return x
	case int32:
		if x >= 0 {
			return uint64(x)
		}
	case int:
		if x >= 0 {
			return uint64(x)
		}
	}
	return 0
}

// LocalGeoIP wraps bundled local GeoLite2-City.mmdb and GeoLite2-ASN.mmdb readers.
type LocalGeoIP struct {
	Dir     string
	CityDB  *MMDBReader
	ASNDB   *MMDBReader
	CityErr error
	ASNErr  error
}

// GetLocalGeoIP lazily loads the local GeoIP databases.
func GetLocalGeoIP() *LocalGeoIP { return getLocalGeoIP() }

// ReloadLocalGeoIP replaces the active GeoIP reader using dir (or auto-detect when empty).
func ReloadLocalGeoIP(dir string) *LocalGeoIP {
	if dir == "" {
		dir = findGeoIPDir()
	}
	inst := loadLocalGeoIP(dir)
	localGeoIPMu.Lock()
	localGeoIPInst = inst
	localGeoIPInit = true
	localGeoIPMu.Unlock()
	return inst
}

// getLocalGeoIP lazily loads the local project/app GeoIP databases.
func getLocalGeoIP() *LocalGeoIP {
	localGeoIPMu.Lock()
	defer localGeoIPMu.Unlock()
	if !localGeoIPInit {
		localGeoIPInst = loadLocalGeoIP(findGeoIPDir())
		localGeoIPInit = true
	}
	return localGeoIPInst
}

// DefaultGeoIPDir returns the active DailyTools geoip directory managed by appdata.
func DefaultGeoIPDir() string {
	return appdata.GeoIPDir()
}

// GeoIPFileStatus describes a single offline MMDB database file.
type GeoIPFileStatus struct {
	Name   string
	Path   string
	Exists bool
	Size   int64
}

// GeoIPInventory reports presence and sizes of the two required GeoLite2 databases.
type GeoIPInventory struct {
	Dir     string
	City    GeoIPFileStatus
	ASN     GeoIPFileStatus
	Missing []string
}

// Ready reports whether both GeoLite2-City.mmdb and GeoLite2-ASN.mmdb are present.
func (inv GeoIPInventory) Ready() bool {
	return inv.City.Exists && inv.ASN.Exists
}

// InspectGeoIP checks dir for GeoLite2-City.mmdb and GeoLite2-ASN.mmdb.
// If dir is empty, the currently loaded GeoIP directory or DefaultGeoIPDir() is inspected.
func InspectGeoIP(dir string) GeoIPInventory {
	if dir == "" {
		if cur := GetLocalGeoIP(); cur != nil && cur.Dir != "" {
			dir = cur.Dir
		} else {
			dir = DefaultGeoIPDir()
		}
	}
	inv := GeoIPInventory{
		Dir:  dir,
		City: inspectGeoIPFile(dir, GeoIPCityFileName),
		ASN:  inspectGeoIPFile(dir, GeoIPASNFileName),
	}
	if !inv.City.Exists {
		inv.Missing = append(inv.Missing, GeoIPCityFileName)
	}
	if !inv.ASN.Exists {
		inv.Missing = append(inv.Missing, GeoIPASNFileName)
	}
	return inv
}

func inspectGeoIPFile(dir, name string) GeoIPFileStatus {
	full := filepath.Join(dir, name)
	st, err := os.Stat(full)
	if err != nil || st.IsDir() || st.Size() == 0 {
		return GeoIPFileStatus{Name: name, Path: full}
	}
	return GeoIPFileStatus{
		Name:   name,
		Path:   full,
		Exists: true,
		Size:   st.Size(),
	}
}

func findGeoIPDir() string {
	var candidates []string
	appGeo := appdata.GeoIPDir()
	if appdata.IsCustomDir() && appGeo != "" {
		candidates = append(candidates, appGeo)
	}
	if exe, err := os.Executable(); err == nil {
		exeDir := filepath.Dir(exe)
		candidates = append(candidates,
			filepath.Join(exeDir, "geoip"),
			exeDir,
			filepath.Join(filepath.Dir(exeDir), "geoip"),
		)
	}
	if cwd, err := os.Getwd(); err == nil {
		candidates = append(candidates,
			filepath.Join(cwd, "geoip"),
			cwd,
		)
	}
	if !appdata.IsCustomDir() && appGeo != "" {
		candidates = append(candidates, appGeo)
	}
	for _, dir := range candidates {
		if fileExists(filepath.Join(dir, GeoIPCityFileName)) || fileExists(filepath.Join(dir, GeoIPASNFileName)) {
			return dir
		}
	}
	return ""
}

func loadLocalGeoIP(dir string) *LocalGeoIP {
	g := &LocalGeoIP{Dir: dir}
	if dir == "" {
		g.CityErr = errors.New("未找到 geoip/GeoLite2-City.mmdb")
		g.ASNErr = errors.New("未找到 geoip/GeoLite2-ASN.mmdb")
		return g
	}
	cityPath := filepath.Join(dir, "GeoLite2-City.mmdb")
	if fileExists(cityPath) {
		g.CityDB, g.CityErr = OpenMMDB(cityPath)
	} else {
		g.CityErr = errors.New("缺少 GeoLite2-City.mmdb")
	}
	asnPath := filepath.Join(dir, "GeoLite2-ASN.mmdb")
	if fileExists(asnPath) {
		g.ASNDB, g.ASNErr = OpenMMDB(asnPath)
	} else {
		g.ASNErr = errors.New("缺少 GeoLite2-ASN.mmdb")
	}
	return g
}

// Ready reports whether both offline MMDB files loaded cleanly.
func (g *LocalGeoIP) Ready() bool {
	return g != nil && g.CityDB != nil && g.ASNDB != nil
}

// Status returns a short Chinese label describing local GeoIP availability.
func (g *LocalGeoIP) Status() string {
	if g == nil {
		return "缺少 geoip/"
	}
	switch {
	case g.CityDB != nil && g.ASNDB != nil:
		return "离线库已就绪"
	case g.CityDB != nil:
		return "仅 City 库"
	case g.ASNDB != nil:
		return "仅 ASN 库"
	default:
		return "缺少 geoip/*.mmdb"
	}
}

// LookupCity looks up country, ISO country code, region, city and IANA timezone locally.
func (g *LocalGeoIP) LookupCity(ipStr string) (country, countryCode, region, city, timezone string, ok bool) {
	if g == nil || g.CityDB == nil {
		return "", "", "", "", "", false
	}
	ip := net.ParseIP(ipStr)
	if ip == nil {
		return "", "", "", "", "", false
	}
	rec, found, err := g.CityDB.Lookup(ip)
	if err != nil || !found {
		return "", "", "", "", "", false
	}
	if cm, ok := rec["country"].(map[string]any); ok {
		if iso, ok := cm["iso_code"].(string); ok {
			countryCode = iso
		}
		country = pickLocalizedName(cm["names"])
	}
	if subs, ok := rec["subdivisions"].([]any); ok && len(subs) > 0 {
		if sm, ok := subs[0].(map[string]any); ok {
			region = pickLocalizedName(sm["names"])
		}
	}
	if ctm, ok := rec["city"].(map[string]any); ok {
		city = pickLocalizedName(ctm["names"])
	}
	if loc, ok := rec["location"].(map[string]any); ok {
		if tz, ok := loc["time_zone"].(string); ok {
			timezone = tz
		}
	}
	return country, countryCode, region, city, timezone, true
}

// LookupASN looks up the autonomous system number and organization locally.
func (g *LocalGeoIP) LookupASN(ipStr string) (asnNum int, org string, ok bool) {
	if g == nil || g.ASNDB == nil {
		return 0, "", false
	}
	ip := net.ParseIP(ipStr)
	if ip == nil {
		return 0, "", false
	}
	rec, found, err := g.ASNDB.Lookup(ip)
	if err != nil || !found {
		return 0, "", false
	}
	asnNum = int(asUint64(rec["autonomous_system_number"]))
	if o, ok := rec["autonomous_system_organization"].(string); ok {
		org = o
	}
	return asnNum, org, asnNum > 0 || org != ""
}

func pickLocalizedName(v any) string {
	nm, ok := v.(map[string]any)
	if !ok {
		return ""
	}
	if zh, ok := nm["zh-CN"].(string); ok && zh != "" {
		return zh
	}
	if en, ok := nm["en"].(string); ok && en != "" {
		return en
	}
	for _, anyV := range nm {
		if s, ok := anyV.(string); ok && s != "" {
			return s
		}
	}
	return ""
}
