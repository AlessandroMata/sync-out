package nodestats

import (
	"testing"
	"time"
)

type fakeIPs struct{ rows map[[2]string]IPVisto }

func (s *fakeIPs) SaveIPsVistos(up []IPVisto, apagar []string, min int64) error {
	for _, h := range apagar {
		for k := range s.rows {
			if k[0] == h {
				delete(s.rows, k)
			}
		}
	}
	for _, r := range up {
		s.rows[[2]string{r.NodeHash, r.IP}] = r
	}
	for k, r := range s.rows {
		if r.VistoEm < min {
			delete(s.rows, k)
		}
	}
	return nil
}
func (s *fakeIPs) LoadIPsVistos(min int64) ([]IPVisto, error) {
	var out []IPVisto
	for _, r := range s.rows {
		if r.VistoEm >= min {
			out = append(out, r)
		}
	}
	return out, nil
}

func TestIPsVistosAcumulaExpiraEPersiste(t *testing.T) {
	now := time.Unix(1_000_000, 0)
	v := NewIPsVistos()
	v.now = func() time.Time { return now }
	v.Registrar("n1", "1.1.1.1")
	now = now.Add(time.Hour)
	v.Registrar("n1", "1.1.1.2")
	if l := v.Lista("n1"); len(l) != 2 || l[0].IP != "1.1.1.2" || !v.Tem("n1", "1.1.1.1") {
		t.Fatalf("acumula: %+v", l)
	}
	st := &fakeIPs{rows: map[[2]string]IPVisto{}}
	if err := v.Flush(st); err != nil || len(st.rows) != 2 {
		t.Fatalf("flush: %v %v", st.rows, err)
	}
	v2 := NewIPsVistos() // reinício
	v2.now = v.now
	if err := v2.Load(st); err != nil || len(v2.Lista("n1")) != 2 {
		t.Fatalf("load: %v", err)
	}
	now = now.Add(23*time.Hour + time.Minute) // o 1º IP passa das 24 h
	if l := v.Lista("n1"); len(l) != 1 || l[0].IP != "1.1.1.2" || v.Tem("n1", "1.1.1.1") {
		t.Fatalf("expira: %+v", l)
	}
	if err := v.Flush(st); err != nil || len(st.rows) != 1 {
		t.Fatalf("flush poda: %v %v", st.rows, err)
	}
	v.Esquecer("n1")
	if err := v.Flush(st); err != nil || len(st.rows) != 0 || len(v.Resp("n1")) != 0 {
		t.Fatalf("esquecer: %v", st.rows)
	}
}
