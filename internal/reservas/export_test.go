package reservas

import "context"

// VerificarDuplicados exposes verificarDuplicados to the external tests.
func (m *Manager) VerificarDuplicados() { m.verificarDuplicados() }

// VerificarLeases exposes verificarLeases to the external tests.
func (m *Manager) VerificarLeases() { m.verificarLeases() }

// MedirContas / VerificarIPUnico expose the ip-unico steps to the external tests.
func (m *Manager) MedirContas(ctx context.Context, hash string) { m.medirContas(ctx, hash) }
func (m *Manager) VerificarIPUnico(ctx context.Context)         { m.verificarIPUnico(ctx) }

// LockTroca takes the swap mutex; the returned func releases it.
func (m *Manager) LockTroca() func() { m.trocaMu.Lock(); return m.trocaMu.Unlock }

// TetoNode / TetoGlobal report whether the block-rotation caps are consumed.
func (m *Manager) TetoNode(tag string) bool {
	m.trocaMu.Lock()
	defer m.trocaMu.Unlock()
	return m.tetoNode(tag, m.now())
}
func (m *Manager) TetoGlobal() bool {
	m.trocaMu.Lock()
	defer m.trocaMu.Unlock()
	return m.tetoGlobal(m.now())
}
