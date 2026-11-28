package app

// WorkInFlight counts what a restart would break on this machine: agent
// sessions, the driver's steps (checks) and merge-queue passes under way.
// An update waits for it to reach zero; stopping a check midway threw away
// minutes of a suite and started it over.
func (s *Service) WorkInFlight() int {
	n := len(s.runtime.Sessions())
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
