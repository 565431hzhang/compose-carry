package carry

import (
	"fmt"
	"strings"
	"testing"
)

// Time the entire check, including parsing projected Docker output, but no daemon I/O.
func BenchmarkCheckResources(b *testing.B) {
	for _, kind := range []string{"volume", "network"} {
		for _, n := range []int{16, 1000, 10000} {
			b.Run(fmt.Sprintf("%s/%d", kind, n), func(b *testing.B) {
				var data strings.Builder
				resources := make([]Resource, n)
				for i := range resources {
					name := fmt.Sprintf("item-%08d", i)
					if kind == "volume" {
						fmt.Fprintf(&data, "\"%s\"\n", name)
					} else {
						id := fmt.Sprintf("%08x%056x", n-i, i)
						fmt.Fprintf(&data, "[\"%s\",\"%s\"]\n", id, name)
						if i%2 == 0 {
							name = id[:12]
						}
					}
					resources[i] = Resource{Kind: kind, Name: name}
				}
				payload := []byte(data.String())
				query := func(string) ([]byte, error) { return payload, nil }
				b.ReportAllocs()
				for b.Loop() {
					if report := CheckResources(resources, "test", query); report.Summary.Present != n || report.ExitCode != 0 {
						b.Fatal(report.Summary)
					}
				}
			})
		}
	}
}

func BenchmarkSharedNetwork(b *testing.B) {
	for _, n := range []int{1000, 10000} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			var config strings.Builder
			config.WriteString(`{"services":{`)
			for i := range n {
				if i > 0 {
					config.WriteByte(',')
				}
				fmt.Fprintf(&config, `"service-%08d":{}`, i)
			}
			config.WriteString(`},"networks":{"default":{"external":true}}}`)
			data := []byte(config.String())
			b.ReportAllocs()
			for b.Loop() {
				rs, err := ParseResources(data)
				if err != nil || len(rs) != 1 || len(rs[0].References) != n {
					b.Fatal("unexpected shared network references", err)
				}
			}
		})
	}
}
