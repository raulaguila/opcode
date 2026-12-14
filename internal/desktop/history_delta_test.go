package desktop

import (
	"bytes"
	"fmt"
	"net/http/httptest"
	"strconv"
	"testing"
)

func BenchmarkHistoryReload(b *testing.B) {
	s := historyServer(b, 1000)
	handler := s.Handler()
	req := httptest.NewRequest("GET", "http://"+s.host+"/api/sessions/s", nil)
	req.Header.Set("X-Opcode-Key", s.key)
	for _, delta := range []bool{false, true} {
		b.Run(fmt.Sprint("delta=", delta), func(b *testing.B) {
			handler.ServeHTTP(httptest.NewRecorder(), req.Clone(req.Context()))
			b.ResetTimer()
			total := 0
			for range b.N {
				r := req.Clone(req.Context())
				if delta {
					r.URL.RawQuery = "since=" + strconv.FormatUint(s.history.revision, 10)
				}
				w := httptest.NewRecorder()
				handler.ServeHTTP(w, r)
				if w.Code != 200 || (delta && !bytes.Contains(w.Body.Bytes(), []byte(`"keep":100`))) {
					b.Fatal(w.Code, w.Body.Len())
				}
				total += w.Body.Len()
			}
			b.ReportMetric(float64(total)/float64(b.N), "respB/op")
		})
	}
}
