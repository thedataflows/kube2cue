// Package render turns a local Helm chart or Kustomize root into one YAML stream.
package render

import (
	"fmt"

	"helm.sh/helm/v4/pkg/action"
	"helm.sh/helm/v4/pkg/chart"
	"helm.sh/helm/v4/pkg/chart/loader"
	"helm.sh/helm/v4/pkg/cli/values"
	"helm.sh/helm/v4/pkg/getter"
	release "helm.sh/helm/v4/pkg/release/v1"
)

// Helm renders the chart at path (directory or .tgz) with the values files, in order.
// It includes CRDs and rejects charts that render hooks.
func Helm(path string, valueFiles []string, name, namespace string) ([]byte, error) {
	ch, err := loader.Load(path)
	if err != nil {
		return nil, fmt.Errorf("helm: load chart %s: %w", path, err)
	}
	ac, err := chart.NewAccessor(ch)
	if err != nil {
		return nil, fmt.Errorf("helm: %s: %w", path, err)
	}
	if err := action.CheckDependencies(ch, ac.MetaDependencies()); err != nil {
		return nil, fmt.Errorf("helm: %s: %w; vendor the dependencies with 'helm dependency build'", path, err)
	}
	vals, err := (&values.Options{ValueFiles: valueFiles}).MergeValues(getter.Providers{})
	if err != nil {
		return nil, fmt.Errorf("helm: %w", err)
	}

	install := action.NewInstall(action.NewConfiguration())
	install.DryRunStrategy = action.DryRunClient
	install.ReleaseName = name
	install.Namespace = namespace
	install.IncludeCRDs = true
	install.Replace = true // skip the release name check
	res, err := install.Run(ch, vals)
	if err != nil {
		return nil, fmt.Errorf("helm: render %s: %w", path, err)
	}
	rel, ok := res.(*release.Release)
	if !ok {
		return nil, fmt.Errorf("helm: unexpected release type %T", res)
	}
	for _, h := range rel.Hooks {
		return nil, fmt.Errorf("helm: %s: hook %s %s (%v) is not supported; remove the hook or render it separately", path, h.Kind, h.Path, h.Events)
	}
	return []byte(rel.Manifest), nil
}
