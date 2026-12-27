package tipiti

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"path"
	"strings"
	"sync"
	"time"
)

const (
	oncProgMount  uint32 = 100005
	oncProgNFS    uint32 = 100003
	oncMountMNT   uint32 = 1
	oncNFSLookup  uint32 = 3
	oncNFSRead    uint32 = 6
	nfs3ReadChunk uint32 = 256 * 1024
	nfs3OK        uint32 = 0
	nfs3ErrNoEnt  uint32 = 2
	maxRPCRecord  uint32 = 4 * 1024 * 1024
)

// nfs3Client is a minimal ONC-RPC v2 / MOUNT v3 / NFSv3 read-only TCP client.
type nfs3Client struct {
	mu     sync.Mutex
	conn   net.Conn
	nextID uint32
	rootFH []byte
	closed bool
}

func dialNFS3(addr string, timeout time.Duration) (*nfs3Client, error) {
	conn, err := net.DialTimeout("tcp", addr, timeout)
	if err != nil {
		return nil, fmt.Errorf("dial nfs3 %s: %w", addr, err)
	}
	c := &nfs3Client{conn: conn, nextID: 1}
	fh, err := c.mountRoot()
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	c.rootFH = fh
	return c, nil
}

func (c *nfs3Client) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return nil
	}
	c.closed = true
	return c.conn.Close()
}

func (c *nfs3Client) Open(relPath string) (io.ReadCloser, error) {
	cleaned := path.Clean(strings.TrimPrefix(relPath, "/"))
	if cleaned == "." || cleaned == "" || strings.HasPrefix(cleaned, "..") {
		return nil, fmt.Errorf("nfs3 open: invalid path %q", relPath)
	}
	fh := c.rootFH
	for _, seg := range strings.Split(cleaned, "/") {
		if seg == "" || seg == "." {
			continue
		}
		nextFH, err := c.lookup(fh, seg)
		if err != nil {
			return nil, fmt.Errorf("nfs3 lookup %q (%s): %w", relPath, seg, err)
		}
		fh = nextFH
	}
	return &nfs3FileReader{client: c, fh: fh}, nil
}

func (c *nfs3Client) mountRoot() ([]byte, error) {
	var enc xdrEnc
	enc.putString("/")
	rep, err := c.callRPC(oncProgMount, 3, oncMountMNT, enc.buf)
	if err != nil {
		return nil, err
	}
	dec := xdrDec{b: rep}
	status, ok := dec.getU32()
	if !ok || status != nfs3OK {
		return nil, fmt.Errorf("nfs3 mount failed: status=%d", status)
	}
	fh, ok := dec.getOpaque()
	if !ok || len(fh) == 0 {
		return nil, errors.New("nfs3 mount returned empty root handle")
	}
	return append([]byte(nil), fh...), nil
}

func (c *nfs3Client) lookup(dirFH []byte, name string) ([]byte, error) {
	var enc xdrEnc
	enc.putOpaque(dirFH)
	enc.putString(name)
	rep, err := c.callRPC(oncProgNFS, 3, oncNFSLookup, enc.buf)
	if err != nil {
		return nil, err
	}
	dec := xdrDec{b: rep}
	status, ok := dec.getU32()
	if !ok {
		return nil, errors.New("nfs3 lookup: truncated status")
	}
	if status == nfs3ErrNoEnt {
		return nil, fmt.Errorf("not found: %s", name)
	}
	if status != nfs3OK {
		return nil, fmt.Errorf("status=%d", status)
	}
	fh, ok := dec.getOpaque()
	if !ok || len(fh) == 0 {
		return nil, errors.New("nfs3 lookup: empty file handle")
	}
	return append([]byte(nil), fh...), nil
}

func (c *nfs3Client) readAt(fh []byte, offset uint64, count uint32) ([]byte, bool, error) {
	var enc xdrEnc
	enc.putOpaque(fh)
	enc.putU64(offset)
	enc.putU32(count)
	rep, err := c.callRPC(oncProgNFS, 3, oncNFSRead, enc.buf)
	if err != nil {
		return nil, false, err
	}
	dec := xdrDec{b: rep}
	status, ok := dec.getU32()
	if !ok {
		return nil, false, errors.New("nfs3 read: truncated status")
	}
	if !dec.skipPostOpAttr() {
		return nil, false, errors.New("nfs3 read: truncated post_op_attr")
	}
	if status != nfs3OK {
		return nil, false, fmt.Errorf("nfs3 read status=%d", status)
	}
	if _, ok := dec.getU32(); !ok {
		return nil, false, errors.New("nfs3 read: truncated count")
	}
	eofFlag, ok := dec.getU32()
	if !ok {
		return nil, false, errors.New("nfs3 read: truncated eof")
	}
	data, ok := dec.getOpaque()
	if !ok {
		return nil, false, errors.New("nfs3 read: truncated payload")
	}
	return data, eofFlag != 0, nil
}

func (c *nfs3Client) callRPC(prog, vers, proc uint32, body []byte) ([]byte, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return nil, errors.New("nfs3 client closed")
	}
	xid := c.nextID
	c.nextID++
	var req xdrEnc
	req.putU32(xid)
	req.putU32(0) // CALL
	req.putU32(2) // RPC v2
	req.putU32(prog)
	req.putU32(vers)
	req.putU32(proc)
	req.putU32(0) // cred flavor AUTH_NULL
	req.putU32(0) // cred length
	req.putU32(0) // verf flavor AUTH_NULL
	req.putU32(0) // verf length
	req.buf = append(req.buf, body...)

	_ = c.conn.SetDeadline(time.Now().Add(30 * time.Second))
	var hdr [4]byte
	binary.BigEndian.PutUint32(hdr[:], uint32(len(req.buf))|0x80000000)
	if _, err := c.conn.Write(hdr[:]); err != nil {
		return nil, err
	}
	if _, err := c.conn.Write(req.buf); err != nil {
		return nil, err
	}
	msg, err := readRPCRecord(c.conn)
	if err != nil {
		return nil, err
	}
	dec := xdrDec{b: msg}
	rxid, ok1 := dec.getU32()
	mtype, ok2 := dec.getU32()
	rstat, ok3 := dec.getU32()
	if !ok1 || !ok2 || !ok3 || rxid != xid || mtype != 1 || rstat != 0 {
		return nil, fmt.Errorf("nfs3 rpc rejected: xid=%d/%d mtype=%d rstat=%d", rxid, xid, mtype, rstat)
	}
	if _, ok := dec.getU32(); !ok {
		return nil, errors.New("nfs3 rpc truncated verf flavor")
	}
	if _, ok := dec.getOpaque(); !ok {
		return nil, errors.New("nfs3 rpc truncated verf body")
	}
	astat, ok := dec.getU32()
	if !ok || astat != 0 {
		return nil, fmt.Errorf("nfs3 rpc accept_stat=%d", astat)
	}
	return dec.b[dec.p:], nil
}

func readRPCRecord(r io.Reader) ([]byte, error) {
	var msg []byte
	var hdr [4]byte
	for {
		if _, err := io.ReadFull(r, hdr[:]); err != nil {
			return nil, err
		}
		raw := binary.BigEndian.Uint32(hdr[:])
		last := (raw & 0x80000000) != 0
		fragLen := raw & 0x7fffffff
		if fragLen > maxRPCRecord {
			return nil, fmt.Errorf("nfs3 rpc fragment too large: %d", fragLen)
		}
		start := len(msg)
		msg = append(msg, make([]byte, int(fragLen))...)
		if _, err := io.ReadFull(r, msg[start:]); err != nil {
			return nil, err
		}
		if last {
			return msg, nil
		}
	}
}

type nfs3FileReader struct {
	client *nfs3Client
	fh     []byte
	offset uint64
	buf    []byte
	eof    bool
}

func (r *nfs3FileReader) Read(p []byte) (int, error) {
	if len(r.buf) == 0 {
		if r.eof {
			return 0, io.EOF
		}
		chunk, eof, err := r.client.readAt(r.fh, r.offset, nfs3ReadChunk)
		if err != nil {
			return 0, err
		}
		r.offset += uint64(len(chunk))
		r.eof = eof
		r.buf = chunk
		if len(r.buf) == 0 {
			return 0, io.EOF
		}
	}
	n := copy(p, r.buf)
	r.buf = r.buf[n:]
	return n, nil
}

func (r *nfs3FileReader) Close() error { return nil }

type xdrEnc struct{ buf []byte }

func (e *xdrEnc) putU32(v uint32) {
	var b [4]byte
	binary.BigEndian.PutUint32(b[:], v)
	e.buf = append(e.buf, b[:]...)
}

func (e *xdrEnc) putU64(v uint64) {
	var b [8]byte
	binary.BigEndian.PutUint64(b[:], v)
	e.buf = append(e.buf, b[:]...)
}

func (e *xdrEnc) putOpaque(data []byte) {
	e.putU32(uint32(len(data)))
	e.buf = append(e.buf, data...)
	if pad := (4 - len(data)%4) % 4; pad > 0 {
		e.buf = append(e.buf, make([]byte, pad)...)
	}
}

func (e *xdrEnc) putString(s string) { e.putOpaque([]byte(s)) }

type xdrDec struct {
	b []byte
	p int
}

func (d *xdrDec) getU32() (uint32, bool) {
	if d.p+4 > len(d.b) {
		return 0, false
	}
	v := binary.BigEndian.Uint32(d.b[d.p : d.p+4])
	d.p += 4
	return v, true
}

func (d *xdrDec) getOpaque() ([]byte, bool) {
	n, ok := d.getU32()
	if !ok {
		return nil, false
	}
	pad := (4 - int(n)%4) % 4
	end := d.p + int(n) + pad
	if int(n) < 0 || end > len(d.b) {
		return nil, false
	}
	out := d.b[d.p : d.p+int(n)]
	d.p = end
	return out, true
}

func (d *xdrDec) skipPostOpAttr() bool {
	present, ok := d.getU32()
	if !ok {
		return false
	}
	if present == 0 {
		return true
	}
	// RFC 1813 fattr3 is fixed-width 84 bytes.
	if d.p+84 > len(d.b) {
		return false
	}
	d.p += 84
	return true
}
