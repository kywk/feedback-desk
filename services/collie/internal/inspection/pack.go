package inspection

import (
	"bufio"
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"io"
	"sort"
	"strings"
)

type objects struct {
	dir     string
	budget  int
	indexes map[string][]byte
}

// Read only v2 indexes and their paired packs. Offsets are hints, never
// authorities: verify the reconstructed Git object against the requested OID.
func (s *objects) indexesFor(n int) error {
	d, e := walk(s.dir, ".git/objects/pack", true)
	if e != nil {
		return denied
	}
	defer d.Close()
	names, e := d.Readdirnames(1025)
	if (e != nil && e != io.EOF) || len(names) > 1024 {
		return denied
	}
	s.indexes = map[string][]byte{}
	remaining := 64 << 20
	for _, name := range names {
		id := strings.TrimSuffix(strings.TrimPrefix(name, "pack-"), ".idx")
		if name != "pack-"+id+".idx" || len(id) != 2*n || !oid.MatchString(id) {
			continue
		}
		prefix := ".git/objects/pack/pack-" + id
		idx, e := read(s.dir, prefix+".idx", int64(remaining))
		if e != nil || len(idx) < 1032+2*n || string(idx[:8]) != "\xfftOc\x00\x00\x00\x02" {
			return denied
		}
		remaining -= len(idx)
		s.indexes[prefix+".pack"] = idx
	}
	return nil
}

func (s *objects) lookup(id, kind string, depth int) ([]byte, error) {
	key, _ := hex.DecodeString(id)
	n := len(key)
	if s.indexes == nil && s.indexesFor(n) != nil {
		return nil, denied
	}
	for name, idx := range s.indexes {
		count := int(binary.BigEndian.Uint32(idx[1028:]))
		if count < 0 || count > (len(idx)-1032-2*n)/(n+8) {
			return nil, denied
		}
		keys := idx[1032 : 1032+n*count]
		i := sort.Search(count, func(i int) bool { return bytes.Compare(keys[i*n:(i+1)*n], key) >= 0 })
		if i == count || !bytes.Equal(keys[i*n:(i+1)*n], key) {
			continue
		}
		offsets := idx[1032+(n+4)*count : len(idx)-2*n]
		off := int64(binary.BigEndian.Uint32(offsets[i*4:]))
		if off >= 1<<31 {
			pos := int64(count)*4 + (off-(1<<31))*8
			if pos+8 > int64(len(offsets)) {
				return nil, denied
			}
			off = int64(binary.BigEndian.Uint64(offsets[pos:]))
		}
		f, e := open(s.dir, name)
		if e != nil {
			return nil, denied
		}
		defer f.Close()
		var header [12]byte
		if _, e = io.ReadFull(f, header[:]); e != nil || string(header[:8]) != "PACK\x00\x00\x00\x02" || binary.BigEndian.Uint32(header[8:]) != uint32(count) {
			return nil, denied
		}
		body, e := s.unpack(f, off, n, kind, depth)
		if e != nil || hash(append([]byte(fmt.Sprintf("%s %d\x00", kind, len(body))), body...), len(id)) != id {
			return nil, denied
		}
		return body, nil
	}
	return nil, denied
}

func (s *objects) unpack(f io.ReaderAt, off int64, n int, kind string, depth int) ([]byte, error) {
	if depth > 64 || off < 12 || off > 1<<48 {
		return nil, denied
	}
	r := bufio.NewReader(io.NewSectionReader(f, off, 5<<20))
	b, e := r.ReadByte()
	if e != nil {
		return nil, denied
	}
	typ := b >> 4 & 7
	size := int(b & 15)
	for shift := 4; b&128 != 0; shift += 7 {
		b, e = r.ReadByte()
		if e != nil || shift > 18 {
			return nil, denied
		}
		size |= int(b&127) << shift
	}
	s.budget -= size + 1
	if size > 4<<20 || s.budget < 0 {
		return nil, denied
	}
	var base []byte
	switch typ {
	case 1, 2, 3:
		if kind != [...]string{"", "commit", "tree", "blob"}[typ] {
			return nil, denied
		}
	case 6: // OFS_DELTA uses a biased big-endian distance.
		var distance int64
		for {
			b, e = r.ReadByte()
			if e != nil || distance > off {
				return nil, denied
			}
			distance = distance<<7 | int64(b&127)
			if b&128 == 0 {
				break
			}
			distance++
		}
		if distance == 0 {
			return nil, denied
		}
		base, e = s.unpack(f, off-distance, n, kind, depth+1)
	case 7:
		key := make([]byte, n)
		if _, e = io.ReadFull(r, key); e != nil {
			return nil, denied
		}
		if depth >= 64 {
			return nil, denied
		}
		base, e = s.lookup(hex.EncodeToString(key), kind, depth+1)
	default:
		return nil, denied
	}
	if e != nil {
		return nil, denied
	}
	z, e := zlib.NewReader(r)
	if e != nil {
		return nil, denied
	}
	defer z.Close()
	data, e := io.ReadAll(io.LimitReader(z, int64(size)+1))
	if e != nil || len(data) != size {
		return nil, denied
	}
	if typ < 6 {
		return data, nil
	}
	return s.delta(base, data)
}

func (s *objects) delta(base, data []byte) ([]byte, error) {
	r := bytes.NewReader(data)
	old, e := binary.ReadUvarint(r)
	if e != nil || old != uint64(len(base)) {
		return nil, denied
	}
	size, e := binary.ReadUvarint(r)
	if e != nil || size > 4<<20 || int(size) > s.budget {
		return nil, denied
	}
	s.budget -= int(size)
	out := make([]byte, 0, int(size))
	for r.Len() > 0 {
		op, _ := r.ReadByte()
		if op == 0 {
			return nil, denied
		}
		if op < 128 {
			if int(op) > r.Len() || int(op) > cap(out)-len(out) {
				return nil, denied
			}
			start := len(data) - r.Len()
			out = append(out, data[start:start+int(op)]...)
			r.Seek(int64(op), io.SeekCurrent)
			continue
		}
		var args [8]byte
		for i := 0; i < 7; i++ {
			if op&(1<<i) != 0 {
				args[i], e = r.ReadByte()
				if e != nil {
					return nil, denied
				}
			}
		}
		start := uint64(binary.LittleEndian.Uint32(args[:4]))
		count := uint64(binary.LittleEndian.Uint32(args[4:]))
		if count == 0 {
			count = 65536
		}
		if start+count > uint64(len(base)) || count > uint64(cap(out)-len(out)) {
			return nil, denied
		}
		out = append(out, base[start:start+count]...)
	}
	if len(out) != int(size) {
		return nil, denied
	}
	return out, nil
}
