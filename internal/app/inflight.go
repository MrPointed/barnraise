package app

// WorkInFlight counts what a restart would break on this machine: agent
// sessions, the driver's steps (checks) and merge-queue passes under way.
// An update waits for it to reach zero; stopping a check midway threw away
// minutes of a suite and started it over.
func (s *Service) WorkInFlight() int {
	n := len(s.runtime.Sessions()) + s.verifiesInFlight()
	for _, name := range s.Projects() {
		p, err := s.Project(name)
		if err != nil {
			continue
		}
		p.mu.Lock()
		for _, who := range p.running {
			if who == "driver" {
				n++
			}
		}
		p.mu.Unlock()
		if p.queueSince.Load() != 0 {
			n++
		}
	}
	return n
}

// ChecksInFlight counts the work in flight that is not an agent session: the
// checks and merges a step's driver runs. An update stops a session after a
// while (its step starts again later), but a check stopped halfway throws
// away all the time it ran: a device check takes an hour and a half.
// The merge queue is not counted: waiting for a repository's CI on a pull
// request goes on after a restart, and counting it held nobira's machine in
// the drain for hours with no new check starting (I-75's sat queued).
func (s *Service) ChecksInFlight() int {
	n := s.verifiesInFlight()
	for _, name := range s.Projects() {
		p, err := s.Project(name)
		if err != nil {
			continue
		}
		p.mu.Lock()
		for _, who := range p.running {
			if who == "driver" {
				n++
			}
		}
		p.mu.Unlock()
	}
	return n
}

// verifiesInFlight counts the checks agents run through verify now: they are
// checks like a step's, and a restart cut one halfway (one-more-bastion
// I-187: its verify was left running orphaned and its session stopped).
func (s *Service) verifiesInFlight() int {
	s.verifyMu.Lock()
	defer s.verifyMu.Unlock()
	return len(s.verifying)
}
