package main

// RDSPresenceTracker is deliberately independent of 57-kHz RF/MPX power.
// Only the RDS decoder's CRC-synchronization state confirms RDS presence.
// An RF noise spike or a station with no decoded group must NEVER light
// the RDS indicator or contribute an apparent RDS level to station surveys.
// RDSDecoder.Synced remains true for a short timeout after the last accepted
// CRC-valid group (see RDSDecoder.Feed), avoiding flicker between groups.
type RDSPresenceTracker struct{}

func (d *RDSPresenceTracker) Update(crcLocked bool) string {
	if crcLocked {
		return "decoded"
	}
	return "absent"
}
