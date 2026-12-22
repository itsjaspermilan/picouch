package cec

import (
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"syscall"
	"unsafe"
)

// Linux CEC API (include/uapi/linux/cec.h).
const (
	ioctlGetCaps     = 0xc04c6100
	ioctlGetPhysAddr = 0x80026101
	ioctlGetLogAddrs = 0x805c6103
	ioctlSetLogAddrs = 0xc05c6104
	ioctlTransmit    = 0xc0386105
	ioctlReceive     = 0xc0386106
	ioctlSetMode     = 0x40046109

	modeInitiator = 0x01
	modeFollower  = 0x10

	txStatusOK = 0x01

	cecVersion14     = 5
	primTypePlayback = 4
	laTypePlayback   = 3
	vendorIDNone     = 0xffffffff
)

// cecMsg mirrors struct cec_msg (56 bytes).
type cecMsg struct {
	txTS, rxTS    uint64
	len, timeout  uint32
	sequence      uint32
	flags         uint32
	msg           [16]byte
	reply         uint8
	rxStatus      uint8
	txStatus      uint8
	txArbLostCnt  uint8
	txNackCnt     uint8
	txLowDriveCnt uint8
	txErrorCnt    uint8
	_             [1]byte
}

// cecLogAddrs mirrors struct cec_log_addrs (92 bytes).
type cecLogAddrs struct {
	logAddr           [4]uint8
	logAddrMask       uint16
	cecVersion        uint8
	numLogAddrs       uint8
	vendorID          uint32
	flags             uint32
	osdName           [15]byte
	primaryDeviceType [4]uint8
	logAddrType       [4]uint8
	allDeviceTypes    [4]uint8
	features          [4][12]uint8
	_                 [1]byte
}

// cecCaps mirrors struct cec_caps (76 bytes).
type cecCaps struct {
	driver       [32]byte
	name         [32]byte
	availLogAddr uint32
	capabilities uint32
	version      uint32
}

var (
	_ [56]byte = [unsafe.Sizeof(cecMsg{})]byte{}
	_ [92]byte = [unsafe.Sizeof(cecLogAddrs{})]byte{}
	_ [76]byte = [unsafe.Sizeof(cecCaps{})]byte{}
)

func ioctl(fd uintptr, req uintptr, arg unsafe.Pointer) error {
	for {
		_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, fd, req, uintptr(arg))
		switch errno {
		case 0:
			return nil
		case syscall.EINTR:
			continue
		default:
			return errno
		}
	}
}

var errTimeout = errors.New("cec: no message")

// device is one /dev/cecN adapter, set up as a playback device and the only follower.
type device struct {
	f       *os.File
	adapter string
}

func openDevice(path, osdName string) (*device, error) {
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return nil, err
	}
	d := &device{f: f}
	var caps cecCaps
	if err := ioctl(f.Fd(), ioctlGetCaps, unsafe.Pointer(&caps)); err != nil {
		f.Close()
		return nil, fmt.Errorf("%s: not a CEC adapter: %w", path, err)
	}
	d.adapter = cString(caps.name[:])
	mode := uint32(modeInitiator | modeFollower)
	if err := ioctl(f.Fd(), ioctlSetMode, unsafe.Pointer(&mode)); err != nil {
		f.Close()
		return nil, fmt.Errorf("%s: cannot become follower (is another CEC program running?): %w", path, err)
	}
	// Replace whatever was configured before (e.g. by cec-ctl) with a single playback device.
	var clear cecLogAddrs
	_ = ioctl(f.Fd(), ioctlSetLogAddrs, unsafe.Pointer(&clear))
	la := cecLogAddrs{cecVersion: cecVersion14, numLogAddrs: 1, vendorID: vendorIDNone}
	copy(la.osdName[:14], osdName)
	la.primaryDeviceType[0] = primTypePlayback
	la.logAddrType[0] = laTypePlayback
	la.allDeviceTypes[0] = 0x10 // CEC_OP_ALL_DEVTYPE_PLAYBACK
	if err := ioctl(f.Fd(), ioctlSetLogAddrs, unsafe.Pointer(&la)); err != nil {
		f.Close()
		return nil, fmt.Errorf("%s: cannot claim a logical address: %w", path, err)
	}
	return d, nil
}

func (d *device) Adapter() string { return d.adapter }

// PhysAddr is the adapter's HDMI physical address; 0xffff while nothing is connected.
func (d *device) PhysAddr() uint16 { return physAddrOf(d.f) }

func physAddrOf(f *os.File) uint16 {
	var pa uint16 = 0xffff
	if ioctl(f.Fd(), ioctlGetPhysAddr, unsafe.Pointer(&pa)) != nil {
		return 0xffff
	}
	return pa
}

// LogAddr is the claimed logical address, or 0xf while unconfigured.
func (d *device) LogAddr() uint8 {
	var la cecLogAddrs
	if ioctl(d.f.Fd(), ioctlGetLogAddrs, unsafe.Pointer(&la)) != nil || la.numLogAddrs == 0 || la.logAddrMask == 0 {
		return 0xf
	}
	return la.logAddr[0]
}

// Transmit sends m (with our logical address as initiator) and waits until it was acknowledged.
func (d *device) Transmit(m []byte) error {
	var msg cecMsg
	msg.len = uint32(copy(msg.msg[:], m))
	msg.msg[0] = d.LogAddr()<<4 | msg.msg[0]&0x0f
	if err := ioctl(d.f.Fd(), ioctlTransmit, unsafe.Pointer(&msg)); err != nil {
		return err
	}
	if msg.txStatus&txStatusOK == 0 {
		return fmt.Errorf("cec: transmit failed (status %#x)", msg.txStatus)
	}
	return nil
}

// Receive waits up to timeoutMS for a message.
func (d *device) Receive(timeoutMS uint32) ([]byte, error) {
	msg := cecMsg{timeout: timeoutMS}
	if err := ioctl(d.f.Fd(), ioctlReceive, unsafe.Pointer(&msg)); err != nil {
		if errors.Is(err, syscall.ETIMEDOUT) {
			return nil, errTimeout
		}
		return nil, err
	}
	n := min(int(msg.len), len(msg.msg))
	return append([]byte(nil), msg.msg[:n]...), nil
}

func (d *device) Close() error { return d.f.Close() }

// findDevice picks the adapter with a TV on the other end, or the first one.
// 0.0.0.0 is the TV's own address, so an adapter that has it is a TV, not us.
func findDevice() (string, error) {
	paths, _ := filepath.Glob("/dev/cec[0-9]*")
	sort.Strings(paths)
	if len(paths) == 0 {
		return "", errors.New("cec: no CEC adapters")
	}
	first := ""
	for _, p := range paths {
		f, err := os.OpenFile(p, os.O_RDWR, 0)
		if err != nil {
			continue
		}
		pa := physAddrOf(f)
		f.Close()
		switch pa {
		case 0x0000:
			continue
		case 0xffff:
			if first == "" {
				first = p
			}
		default:
			return p, nil
		}
	}
	if first == "" {
		return "", errors.New("cec: no CEC adapters for a playback device")
	}
	return first, nil
}

func cString(b []byte) string {
	for i, c := range b {
		if c == 0 {
			return string(b[:i])
		}
	}
	return string(b)
}

func formatPhysAddr(pa uint16) string {
	var b [2]byte
	binary.BigEndian.PutUint16(b[:], pa)
	return fmt.Sprintf("%x.%x.%x.%x", b[0]>>4, b[0]&0xf, b[1]>>4, b[1]&0xf)
}
