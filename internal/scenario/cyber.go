// Copyright The Carnyx Authors
// SPDX-License-Identifier: MIT

package scenario

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/beaglabs/carnyx/formats/pcap"
)

// Network is a small enclave network: a workstation that beacons to an
// unusual TLS client fingerprint, a scanner, and ordinary traffic.
type Network struct {
	Start time.Time
}

const (
	workstation = "10.20.4.17"
	scanner     = "10.20.9.200"
	server      = "10.20.1.5"
	outside     = "203.0.113.50"
	odd         = "t13d1712h2_5b57614c22b0_3d5424432f57"
	browser     = "t13d1516h2_8daaf6152771_e5627efa2ab1"
)

func (n Network) eveTS(d time.Duration) string {
	return n.Start.Add(d).UTC().Format("2006-01-02T15:04:05.000000-0700")
}

func line(v map[string]any) string {
	b, _ := json.Marshal(v)
	return string(b) + "\n"
}

// EVE returns the first seconds of eve.json lines.
func (n Network) EVE(seconds int) string { return n.EVERange(0, seconds) }

// EVERange returns eve.json lines for seconds [from, to).
func (n Network) EVERange(from, to int) string {
	var sb strings.Builder
	flow := int64(1_000_000 + from*3)
	for s := from; s < to; s++ {
		d := time.Duration(s) * time.Second
		flow++
		sb.WriteString(line(map[string]any{"timestamp": n.eveTS(d), "flow_id": flow, "event_type": "flow", "src_ip": workstation, "src_port": 50000 + s, "dest_ip": server, "dest_port": 443, "proto": "TCP", "app_proto": "tls",
			"flow": map[string]any{"pkts_toserver": 12, "pkts_toclient": 10, "bytes_toserver": 1800 + s, "bytes_toclient": 9200, "start": n.eveTS(d), "end": n.eveTS(d + time.Second), "state": "closed"}}))
		if s%5 == 2 {
			flow++
			sb.WriteString(line(map[string]any{"timestamp": n.eveTS(d), "flow_id": flow, "event_type": "tls", "src_ip": workstation, "src_port": 51000 + s, "dest_ip": outside, "dest_port": 443, "proto": "TCP",
				"tls": map[string]any{"sni": "cdn-update.example.net", "version": "TLS 1.3", "ja4": odd, "ja3": map[string]any{"hash": "e7d705a3286e19ea42f587b344ee6865"}}}))
			sb.WriteString(line(map[string]any{"timestamp": n.eveTS(d), "flow_id": flow, "event_type": "alert", "src_ip": workstation, "src_port": 51000 + s, "dest_ip": outside, "dest_port": 443, "proto": "TCP", "app_proto": "tls", "direction": "to_server",
				"alert": map[string]any{"action": "allowed", "gid": 1, "signature_id": 2033966, "rev": 3, "signature": "ET MALWARE Observed Malicious SSL/TLS Certificate (beacon)", "category": "A Network Trojan was detected", "severity": 1},
				"tls": map[string]any{"sni": "cdn-update.example.net", "ja4": odd}}))
		}
		if s == 7 {
			sb.WriteString(line(map[string]any{"timestamp": n.eveTS(d), "event_type": "anomaly", "src_ip": scanner, "src_port": 40000, "dest_ip": server, "dest_port": 22, "proto": "TCP",
				"anomaly": map[string]any{"type": "stream", "event": "stream.pkt_invalid_timestamp", "layer": "proto_detect"}}))
		}
		if s%4 == 0 {
			flow++
			sb.WriteString(line(map[string]any{"timestamp": n.eveTS(d), "flow_id": flow, "event_type": "dns", "src_ip": workstation, "src_port": 53000 + s, "dest_ip": server, "dest_port": 53, "proto": "UDP",
				"dns": map[string]any{"type": "query", "rrname": "cdn-update.example.net", "rrtype": "A"}}))
		}
	}
	return sb.String()
}

// ZeekNoticeTSV is a notice.log in Zeek's default tab-separated form.
func (n Network) ZeekNoticeTSV() string {
	ts := func(d time.Duration) string { return fmt.Sprintf("%.6f", float64(n.Start.Add(d).UnixNano())/1e9) }
	return "#separator \\x09\n#set_separator\t,\n#empty_field\t(empty)\n#unset_field\t-\n#path\tnotice\n#open\t2026-12-03-12-00-00\n" +
		"#fields\tts\tuid\tid.orig_h\tid.orig_p\tid.resp_h\tid.resp_p\tproto\tnote\tmsg\tsub\tsrc\tdst\tp\tactions\tsuppress_for\n" +
		"#types\ttime\tstring\taddr\tport\taddr\tport\tenum\tenum\tstring\tstring\taddr\taddr\tport\tset[enum]\tinterval\n" +
		ts(3*time.Second) + "\t-\t-\t-\t-\t-\t-\tScan::Port_Scan\t" + scanner + " scanned at least 15 unique ports of host " + server + " in 0m2s\tlocal\t" + scanner + "\t" + server + "\t-\tNotice::ACTION_LOG\t3600.000000\n" +
		ts(9*time.Second) + "\tCHx9a1\t" + workstation + "\t51007\t" + outside + "\t443\ttcp\tSSL::Invalid_Server_Cert\tSSL certificate validation failed with (self signed certificate)\tCN=cdn-update.example.net\t" + workstation + "\t" + outside + "\t443\tNotice::ACTION_LOG\t86400.000000\n"
}

// ZeekWeirdTSV is a weird.log.
func (n Network) ZeekWeirdTSV() string {
	ts := fmt.Sprintf("%.6f", float64(n.Start.Add(5*time.Second).UnixNano())/1e9)
	return "#separator \\x09\n#path\tweird\n#fields\tts\tuid\tid.orig_h\tid.orig_p\tid.resp_h\tid.resp_p\tname\taddl\tnotice\tpeer\tsource\n" +
		ts + "\tCw1\t" + scanner + "\t40000\t" + server + "\t22\tinappropriate_FIN\t-\tF\tzeek\tTCP\n"
}

// ZeekConnJSON is a conn.log written as JSON.
func (n Network) ZeekConnJSON(seconds int) string {
	var sb strings.Builder
	for s := range seconds {
		ts := float64(n.Start.Add(time.Duration(s)*time.Second).UnixNano()) / 1e9
		sb.WriteString(line(map[string]any{"ts": ts, "uid": fmt.Sprintf("C%04d", s), "id.orig_h": workstation, "id.orig_p": 50000 + s, "id.resp_h": server, "id.resp_p": 443, "proto": "tcp", "service": "ssl", "duration": 1.02, "orig_bytes": 1800 + s, "resp_bytes": 9200, "conn_state": "SF"}))
		if s%3 == 0 {
			sb.WriteString(line(map[string]any{"ts": ts, "uid": fmt.Sprintf("D%04d", s), "id.orig_h": scanner, "id.orig_p": 40000 + s, "id.resp_h": server, "id.resp_p": 20 + s, "proto": "tcp", "conn_state": "REJ", "orig_bytes": 0, "resp_bytes": 0}))
		}
	}
	return sb.String()
}

// ZeekSSLJSON is an ssl.log written as JSON with the JA4 plugin's field.
func (n Network) ZeekSSLJSON() string {
	var sb strings.Builder
	for i, fp := range []string{browser, browser, odd, browser, odd} {
		ts := float64(n.Start.Add(time.Duration(i*2)*time.Second).UnixNano()) / 1e9
		host, sni := workstation, "intranet.example.mil"
		if fp == odd {
			host, sni = workstation, "cdn-update.example.net"
		}
		sb.WriteString(line(map[string]any{"ts": ts, "uid": fmt.Sprintf("S%d", i), "id.orig_h": host, "id.orig_p": 51000 + i, "id.resp_h": outside, "id.resp_p": 443, "version": "TLSv13", "server_name": sni, "established": true, "ja4": fp}))
	}
	return sb.String()
}

// Capture returns a classic pcap of n small Ethernet frames, one every 10 ms.
func (n Network) Capture(frames int) []byte {
	b := pcap.WriteHeader(1, 65535)
	for i := range frames {
		frame := make([]byte, 60)
		copy(frame, []byte{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 0x08, 0x00})
		frame[59] = byte(i)
		b = append(b, pcap.WriteRecord(n.Start.Add(time.Duration(i)*10*time.Millisecond), frame)...)
	}
	return b
}
