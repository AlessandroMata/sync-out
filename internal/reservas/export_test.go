package reservas

// VerificarDuplicados exposes verificarDuplicados to the external tests.
func (m *Manager) VerificarDuplicados() { m.verificarDuplicados() }

// VerificarLeases exposes verificarLeases to the external tests.
func (m *Manager) VerificarLeases() { m.verificarLeases() }
