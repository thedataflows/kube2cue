package convert

import (
	"fmt"
	"strings"
	"testing"
)

func BenchmarkGenerateRepeatedDeployments(b *testing.B) {
	for _, layout := range []string{"per-object", "single"} {
		for _, extra := range []bool{false, true} {
			for _, count := range []int{8, 16, 24, 32} {
				name := fmt.Sprintf("layout=%s/extra_pod_label=%t/count=%d", layout, extra, count)
				b.Run(name, func(b *testing.B) {
					sources := []Source{{Path: "deployments.yaml", Data: benchmarkDeployments(count, extra)}}
					opts := Options{Layout: layout}
					for b.Loop() {
						if _, err := opts.Generate(sources); err != nil {
							b.Fatal(err)
						}
					}
				})
			}
		}
	}
}

func benchmarkDeployments(count int, extra bool) []byte {
	var out strings.Builder
	for i := range count {
		fmt.Fprintf(&out, `apiVersion: apps/v1
kind: Deployment
metadata: {name: app-%d}
spec:
  replicas: 2
  selector: {matchLabels: {app: demo, instance: prod, component: shop}}
  template:
    metadata:
      labels: {app: demo, instance: prod, component: shop`, i)
		if extra {
			out.WriteString(", extra: enabled")
		}
		out.WriteString(`}
    spec:
      containers: [{name: app, image: "shop:1"}]
`)
		if i+1 < count {
			out.WriteString("---\n")
		}
	}
	return []byte(out.String())
}
