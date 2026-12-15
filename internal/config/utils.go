package config

import (
	"fmt"
	"path"
	"slices"
	"strings"
)

func addPrefix(Namespace, Name, componentName string) string {
	return generateName(Namespace, Name) + "-" + componentName
}

func generateName(Namespace, Name string) string {
	if Namespace != "" {
		return Namespace + "-" + Name
	}
	return Name
}

// prefixInputs prefixes the inputs of component self. A glob is expanded here over the
// pipeline's own sources and transforms rather than passed to Vector, which would expand
// it over the whole merged config. The part after the first dot (the output name) is
// kept as is.
func prefixInputs(namespace, name, self string, inputs []string, own []string) ([]string, error) {
	res := make([]string, 0, len(inputs))
	for _, input := range inputs {
		if !strings.ContainsAny(input, "*?[") {
			res = append(res, addPrefix(namespace, name, input))
			continue
		}
		component, output, hasOutput := strings.Cut(input, ".")
		matched := false
		for _, c := range own {
			if c == self {
				continue
			}
			if ok, err := path.Match(component, c); err != nil {
				return nil, fmt.Errorf("invalid input %q of %s: %w", input, self, err)
			} else if !ok {
				continue
			}
			matched = true
			if hasOutput {
				res = append(res, addPrefix(namespace, name, c)+"."+output)
			} else {
				res = append(res, addPrefix(namespace, name, c))
			}
		}
		if !matched {
			return nil, fmt.Errorf("input %q of %s matches no source or transform of the pipeline", input, self)
		}
	}
	return res, nil
}

// ownComponents returns the sorted names of the sources and transforms a pipeline
// declares, the only components its globs may expand to.
func ownComponents(p *PipelineConfig) []string {
	own := make([]string, 0, len(p.Sources)+len(p.Transforms))
	for k := range p.Sources {
		own = append(own, k)
	}
	for k := range p.Transforms {
		own = append(own, k)
	}
	slices.Sort(own)
	return own
}
