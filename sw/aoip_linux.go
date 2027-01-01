package main

import (
	"context"
	"encoding/binary"
	"log"
	"math/rand/v2"
	"net"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"syscall"
	"time"
	"unsafe"
)

// Match the E1 sender's TTL, loopback and audio DSCP (AF41).
func configureOutput(c *net.UDPConn, audio bool) error {
	raw, err := c.SyscallConn()
	if err != nil {
		return err
	}
	var sockErr error
	err = raw.Control(func(fd uintptr) {
		set := func(opt, value int) {
			if sockErr == nil {
				sockErr = syscall.SetsockoptInt(int(fd), syscall.IPPROTO_IP, opt, value)
			}
		}
		set(syscall.IP_MULTICAST_TTL, 1)
		set(syscall.IP_MULTICAST_LOOP, 0)
		if audio {
			set(syscall.IP_TOS, 34<<2)
		}
	})
	if err != nil {
		return err
	}
	return sockErr
}

// Absolute CLOCK_MONOTONIC deadlines match the E1 sender and ignore changes
// to the SD/RTC date. An interrupted clock_nanosleep retries the same target.
func packetClock() (func(time.Time), func()) {
	runtime.LockOSThread()
	// The board routes Ethernet, SD and DMA IRQs to CPU0. Prefer CPU1 for
	// this worker. On a single-core guest EINVAL leaves affinity unchanged.
	mask := uintptr(2)
	_, _, _ = syscall.RawSyscall(syscall.SYS_SCHED_SETAFFINITY, 0, unsafe.Sizeof(mask), uintptr(unsafe.Pointer(&mask)))
	// The timed sender sleeps at least once per packet. Ask Linux for the
	// lowest round-robin RT priority on this thread only. RESET_ON_FORK
	// leaves child tasks at normal priority. Ordinary scheduling also works
	// in containers or when the kernel denies this request.
	const rr = 2
	const resetOnFork = 0x40000000
	priority := int32(1)
	_, _, schedErr := syscall.RawSyscall(syscall.SYS_SCHED_SETSCHEDULER, 0, rr|resetOnFork, uintptr(unsafe.Pointer(&priority)))
	const monotonic = 1
	const absolute = 1
	var start syscall.Timespec
	wall := time.Now()
	_, _, e := syscall.RawSyscall(syscall.SYS_CLOCK_GETTIME, monotonic, uintptr(unsafe.Pointer(&start)), 0)
	wait := func(target time.Time) {
		if e == 0 {
			t := syscall.NsecToTimespec(start.Nano() + int64(target.Sub(wall)))
			for {
				_, _, err := syscall.RawSyscall6(syscall.SYS_CLOCK_NANOSLEEP, monotonic, absolute, uintptr(unsafe.Pointer(&t)), 0, 0, 0)
				if err == 0 {
					return
				}
				if err != syscall.EINTR {
					break
				}
			}
		}
		time.Sleep(time.Until(target))
	}
	return wait, func() {
		if schedErr == 0 {
			priority = 0
			_, _, err := syscall.RawSyscall(syscall.SYS_SCHED_SETSCHEDULER, 0, 0, uintptr(unsafe.Pointer(&priority)))
			if err != 0 {
				return
			} // let Go retire this locked thread on goroutine exit
		}
		runtime.UnlockOSThread()
	}
}

// The audio clock runs as a second invocation of this binary. It inherits
// two connected sockets and has no access to the HTTP server's heap. The
// analyzer, PDF renderer and SD writer can pause for GC independently.
// FD 3 is the bound RTP socket. FD 4 carries framed PCM and periodic counters.
func init() {
	if len(os.Args) == 3 && os.Args[1] == "--rx1-rtp-worker" {
		period, e := strconv.Atoi(os.Args[2])
		if e != nil || (period != 1 && period != 5) {
			os.Exit(2)
		}
		if syscall.SetNonblock(3, true) != nil || syscall.SetNonblock(4, true) != nil {
			os.Exit(3)
		}
		if _, e = syscall.Getpeername(3); e != nil {
			os.Exit(4)
		}
		if _, e = syscall.Getpeername(4); e != nil {
			os.Exit(5)
		}
		runMediaClock(period)
		os.Exit(0)
	}
}

type mediaEngine struct {
	cmd *exec.Cmd
	ipc *os.File
}

func startMediaClock(udp *net.UDPConn, ptime int) (*mediaEngine, error) {
	media, err := udp.File()
	if err != nil {
		return nil, err
	}
	defer media.Close()
	pair, err := syscall.Socketpair(syscall.AF_UNIX, syscall.SOCK_SEQPACKET|syscall.SOCK_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	parent := os.NewFile(uintptr(pair[0]), "pcm-parent")
	child := os.NewFile(uintptr(pair[1]), "pcm-clock")
	defer child.Close()
	cmd := exec.Command("/proc/self/exe", "--rx1-rtp-worker", strconv.Itoa(ptime))
	// One bounded clock loop per process. Keep Go's background scheduler
	// from periodically interrupting absolute sleeps on 32-bit ARM.
	cmd.Env = []string{"GODEBUG=asyncpreemptoff=1", "GOMAXPROCS=1"}
	cmd.ExtraFiles = []*os.File{media, child}
	cmd.Stderr = os.Stderr
	if err = cmd.Start(); err != nil {
		parent.Close()
		return nil, err
	}
	return &mediaEngine{cmd: cmd, ipc: parent}, nil
}

// Use one datagram per capture block. The input already belongs to
// AudioHub and is never mutated. An empty retune marker flushes old PCM.
func (m *mediaEngine) serve(r *audioRun, metadata func(time.Time, *streamID)) {
	fd := int(m.ipc.Fd())
	finished := make(chan struct{})

	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case <-finished:
				return
			case <-r.stop:
				_ = syscall.Shutdown(fd, syscall.SHUT_WR)
				return
			case b := <-r.in:
				if b == nil {
					b = []byte{0}
				}
				if err := syscall.Sendto(fd, b, syscall.MSG_DONTWAIT|syscall.MSG_NOSIGNAL, nil); err != nil {
					r.queueLost.Add(1)
				}
			}
		}
	}()
	var msg [mediaCounters * 8]byte
	for {
		n, err := m.ipc.Read(msg[:])
		if err != nil || n != len(msg) {
			break
		}
		var st [mediaCounters]uint64
		for i := range st {
			st[i] = binary.LittleEndian.Uint64(msg[8*i:])
		}
		r.packets.Store(st[0])
		r.gaps.Store(st[1])
		r.late.Store(st[2])
		r.worst.Store(st[3])
		r.resyncs.Store(st[4])
		r.buffer.Store(int32(st[5]))
		r.pcm.Store(st[6] != 0)
		r.mediaErr.Store(st[7])
		r.delay99.Store(st[11])
		r.underflows.Store(st[13])
		r.overflows.Store(st[14])
		id := streamID{packets: uint32(st[0]), octets: uint32(st[8]), stamp: uint32(st[9]), ssrc: uint32(st[10])}
		metadata(time.UnixMicro(int64(st[12])), &id)
	}
	close(finished)
	<-done
	m.ipc.Close()
	if err := m.cmd.Wait(); err != nil {
		log.Print("RTP: ", err)
	}
	select {
	case <-r.stop:
	default:
		r.failed.Store(true)
		r.errors.Add(1)
	}
}

const mediaCounters = 15

// Two nonblocking descriptors. No allocation, logging, flash access or
// network name lookup on the packet path. Deadlines stay in monotonic time.
func runMediaClock(ptime int) {
	period := time.Duration(ptime) * time.Millisecond
	n := 48 * ptime
	packet := make([]byte, 12+n*6)
	var pcm [8192]byte
	id := streamID{ssrc: rand.Uint32(), seq: uint16(rand.Uint32()), stamp: rand.Uint32(), marker: true}
	var q pcmRing
	var skew float64
	sleep, release := packetClock()
	defer release()
	next := time.Now()
	wake := next
	var stats [mediaCounters]uint64
	var histogram [101]int
	var histCount int
	var reportAt time.Time
	for {
		for i := 0; i < 32; i++ {
			size, _, err := syscall.RawSyscall(syscall.SYS_READ, 4, uintptr(unsafe.Pointer(&pcm[0])), uintptr(len(pcm)))
			if err == syscall.EAGAIN {
				break
			}
			if err == syscall.EINTR {
				continue
			}
			if err != 0 || size == 0 {
				return
			}
			if size == 1 {
				q = pcmRing{}
				id.marker = true
				skew = 0
			} else if q.add(pcm[:size]) {
				stats[14]++
				stats[1]++
				id.marker = true
			}
		}
		now := time.Now()
		if lag := now.Sub(next); lag >= 40*time.Millisecond {
			skipped := int(lag / period)
			next = next.Add(time.Duration(skipped) * period)
			id.stamp += uint32(skipped * n)
			stats[4]++
			id.marker = true
			q.tail += min(q.available(), skipped*64*ptime)
		}
		if !q.ready && q.available() >= pcmPrefill {
			q.ready = true
			id.marker = true
		}
		if q.ready && q.available() < 64*ptime {
			q.ready = false
			stats[13]++
			stats[1]++
		}
		if q.ready {
			q.fill(packet[12:])
			// Follow the ADC's clock drift from the low-pass filtered FIFO depth.
			// Preserve the RTP timestamp step independently of wall time.
			delta := float64(q.available()-pcmTarget) * .000001
			skew += float64(ptime) * .00025 * (max(-.0004, min(.0004, delta)) - skew)
		} else {
			clear(packet[12:])
		}
		id.header(packet)
		// Prepare the next payload before its deadline, as in E1.
		// On wakeup only a timestamp check and one UDP write remain.
		sleep(wake)
		now = time.Now()
		lag := now.Sub(next)
		if lag > period {
			stats[2]++
		}
		us := uint64(max(0, lag.Microseconds()))
		stats[3] = max(stats[3], us)
		histogram[min(100, us/100)]++
		histCount++
		size, _, err := syscall.RawSyscall(syscall.SYS_WRITE, 3, uintptr(unsafe.Pointer(&packet[0])), uintptr(len(packet)))
		if err == 0 && size == uintptr(len(packet)) {
			id.seq++
			id.marker = false
			stats[0]++
			stats[8] += uint64(n * 6)
		} else {
			id.marker = true
			stats[7]++
		}
		if !now.Before(reportAt) {
			stats[5] = uint64(q.available() / 64)
			stats[6] = 0
			if q.ready {
				stats[6] = 1
			}
			stats[9] = uint64(id.stamp)
			stats[10] = uint64(id.ssrc)
			total := 0
			for i, num := range histogram {
				total += num
				if total*100 >= 99*histCount {
					stats[11] = uint64(i+1) * 100
					break
				}
			}
			clear(histogram[:])
			histCount = 0
			stats[12] = uint64(now.UnixMicro())
			var data [mediaCounters * 8]byte
			for i, v := range stats {
				binary.LittleEndian.PutUint64(data[8*i:], v)
			}
			syscall.RawSyscall(syscall.SYS_WRITE, 4, uintptr(unsafe.Pointer(&data[0])), uintptr(len(data)))
			reportAt = now.Add(500 * time.Millisecond)
		}
		id.stamp += uint32(n)
		next = next.Add(period - time.Duration(float64(period)*skew))
		// Recover a short scheduling delay without a burst or a sample drop.
		wake = next
		if wake.Before(now.Add(period / 2)) {
			wake = now.Add(period / 2)
		}
	}
}

func setMDNSTTL(c *net.UDPConn) {
	if raw, e := c.SyscallConn(); e == nil {
		_ = raw.Control(func(fd uintptr) {
			_ = syscall.SetsockoptInt(int(fd), syscall.IPPROTO_IP, syscall.IP_MULTICAST_TTL, 255)
			_ = syscall.SetsockoptInt(int(fd), syscall.IPPROTO_IP, syscall.IP_TTL, 255)
		})
	}
}

// Bind multiple transmit-only streams to the standard source ports.
func senderReuse(_, _ string, raw syscall.RawConn) error {
	var e error
	if err := raw.Control(func(fd uintptr) { e = syscall.SetsockoptInt(int(fd), syscall.SOL_SOCKET, syscall.SO_REUSEADDR, 1) }); err != nil {
		return err
	}
	return e
}
func dialSender(src, dst *net.UDPAddr) (*net.UDPConn, error) {
	d := net.Dialer{LocalAddr: src, Control: senderReuse}
	c, e := d.Dial("udp4", dst.String())
	if e != nil {
		return nil, e
	}
	return c.(*net.UDPConn), nil
}
func listenSender(src *net.UDPAddr) (*net.UDPConn, error) {
	l := net.ListenConfig{Control: senderReuse}
	c, e := l.ListenPacket(context.Background(), "udp4", src.String())
	if e != nil {
		return nil, e
	}
	return c.(*net.UDPConn), nil
}
