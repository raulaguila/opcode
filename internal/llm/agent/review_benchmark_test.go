package agent

import (
	"fmt"
	"strings"
	"testing"
)

func BenchmarkAuditReviewCost(b *testing.B) {
	for _, n := range []int{100, 1000} {
		source := map[string][]string{}
		for i := range n {
			lines := []string{"func Visit() {", "check(value)", "}"}
			for range 97 {
				lines = append(lines, "var value = 12345")
			}
			source[fmt.Sprintf("file%05d.go", i)] = lines
		}
		finding := auditFinding{Path: "file00000.go", Line: 2, Code: "check(value)"}
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			b.ResetTimer()
			for range b.N {
				if !strings.Contains(auditContext(source, finding), "value") {
					b.Fatal("no context")
				}
			}
		})
	}
}

func BenchmarkDistinctAuditGroups(b *testing.B) {
	for _, n := range []int{100, 1000, 4000} {
		var r auditReport
		for i := range n {
			r.findings = append(r.findings, auditFinding{Severity: "medium", Problem: "issue " + string(rune(0x4E00+i))})
		}
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			for range b.N {
				if len(r.groups("medium")) != n {
					b.Fatal(n)
				}
			}
		})
	}
}

func BenchmarkAbsentDefinitions(b *testing.B) {
	src := map[string][]string{}
	for i := range 1000 {
		src[fmt.Sprintf("file%d.go", i)] = strings.Split(strings.Repeat("var dummy = 12345\n", 100), "\n")
	}
	for _, n := range []int{1, 8, 32} {
		code := ""
		for i := range n {
			code += fmt.Sprintf("unknown_%d ", i)
		}
		finding := auditFinding{Path: "file0.go", Line: 1, Code: code}
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			for range b.N {
				if len(auditContext(src, finding)) != 0 {
					b.Fatal(n)
				}
			}
		})
	}
}
