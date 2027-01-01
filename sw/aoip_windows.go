package main

import (
	"errors"
	"net"
	"time"
)

// Desktop preview never transmits synthetic audio to the production LAN.
func configureOutput(*net.UDPConn, bool) error { return errors.New("demo") }

type mediaEngine struct{}

func startMediaClock(*net.UDPConn, int) (*mediaEngine, error)    { return nil, errors.New("demo") }
func (*mediaEngine) serve(*audioRun, func(time.Time, *streamID)) {}

func setMDNSTTL(c *net.UDPConn) {}

func dialSender(src, dst *net.UDPAddr) (*net.UDPConn, error) { return net.DialUDP("udp4", src, dst) }
func listenSender(src *net.UDPAddr) (*net.UDPConn, error)    { return net.ListenUDP("udp4", src) }
