package provision

// StopAfter makes runs fail between doing a step and noting it.
func (s *Service) StopAfter(f func(step string) error) { s.between = f }
