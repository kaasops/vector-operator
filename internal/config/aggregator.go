package config

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"

	"github.com/stoewer/go-strcase"
	corev1 "k8s.io/api/core/v1"

	"github.com/kaasops/vector-operator/api/v1alpha1"
	"github.com/kaasops/vector-operator/internal/common"
	"github.com/kaasops/vector-operator/internal/pipeline"
)

func BuildAggregatorConfig(params VectorConfigParams, pipelines ...pipeline.Pipeline) (*VectorConfig, error) {
	cfg := newVectorConfig(params)

	cfg.Sources = make(map[string]*Source)
	cfg.Transforms = make(map[string]*Transform)
	cfg.Sinks = make(map[string]*Sink)

	cfg.internal.servicePort = make(map[string]*ServicePort)

	var kubernetesEventsPort int32 = 42000
	var pendingSecrets []pendingSecretRef

	for _, pipeline := range pipelines {
		kubernetesEventsAlreadyExists := false
		p := &PipelineConfig{}
		if err := UnmarshalJson(pipeline.GetSpec(), p); err != nil {
			return nil, fmt.Errorf("failed to unmarshal pipeline %s: %w", pipeline.GetName(), err)
		}
		var comps []map[string]any
		for k, v := range p.Sources {
			settings := v

			switch v.Type {
			case kubernetesEventsType:
				{
					if kubernetesEventsAlreadyExists {
						return nil, fmt.Errorf("pipeline can only contain one source with the type kubernetes_events")
					}
					kubernetesEventsAlreadyExists = true
					address := net.JoinHostPort(net.IPv4zero.String(), strconv.Itoa(int(kubernetesEventsPort)))
					settings = &Source{
						Name: k,
						Type: VectorType,
						Options: map[string]any{
							"address": address,
						},
					}
					err := cfg.internal.addServicePort(&ServicePort{
						IsKubernetesEvents: true,
						Port:               kubernetesEventsPort,
						Protocol:           corev1.ProtocolTCP,
						Namespace:          pipeline.GetNamespace(),
						SourceName:         k,
						PipelineName:       pipeline.GetName(),
						ServiceName:        getServiceName(pipeline.GetAnnotations()[common.AnnotationServiceName], params.AggregatorName, pipeline.GetName()),
					})
					if err != nil {
						return nil, err
					}
					kubernetesEventsPort++
				}
			default:
				{
					port := ServicePort{
						Protocol:     extractProtocol(v.Options),
						Namespace:    pipeline.GetNamespace(),
						SourceName:   k,
						PipelineName: pipeline.GetName(),
						ServiceName:  getServiceName(pipeline.GetAnnotations()[common.AnnotationServiceName], params.AggregatorName, pipeline.GetName()),
					}
					if err := cfg.internal.addSourceServicePort(v.Options["address"], port); err != nil {
						return nil, err
					}
					// Keep inferred aggregators unchanged, including OTLP mixed with Kafka.
					role := pipeline.GetSpec().Role
					if v.Type == OpenTelemetryType && role != nil && *role == v1alpha1.VectorPipelineRoleAggregator {
						port.Protocol = corev1.ProtocolTCP
						for _, endpoint := range []string{"grpc", "http"} {
							options, _ := v.Options[endpoint].(map[string]any)
							port.Endpoint = endpoint
							if err := cfg.internal.addSourceServicePort(options["address"], port); err != nil {
								return nil, err
							}
						}
					}
				}
			}

			v.Name = addPrefix(pipeline.GetNamespace(), pipeline.GetName(), k)
			cfg.Sources[v.Name] = settings
			comps = append(comps, settings.Options)
		}
		own := ownComponents(p)
		for k, v := range p.Transforms {
			v.Name = addPrefix(pipeline.GetNamespace(), pipeline.GetName(), k)
			inputs, err := prefixInputs(pipeline.GetNamespace(), pipeline.GetName(), k, v.Inputs, own)
			if err != nil {
				return nil, err
			}
			v.Inputs = inputs
			cfg.Transforms[v.Name] = v
			comps = append(comps, v.Options)
		}
		for k, v := range p.Sinks {
			v.Name = addPrefix(pipeline.GetNamespace(), pipeline.GetName(), k)
			inputs, err := prefixInputs(pipeline.GetNamespace(), pipeline.GetName(), k, v.Inputs, own)
			if err != nil {
				return nil, err
			}
			v.Inputs = inputs
			cfg.Sinks[v.Name] = v
			comps = append(comps, v.Options)
		}
		if err := processPipelineSecrets(pipeline, params.PipelineSecretGetter, comps, &pendingSecrets); err != nil {
			return nil, err
		}
	}

	// Add exporter pipeline
	if params.InternalMetrics && !isExporterSinkExists(cfg.Sinks) {
		cfg.Sources[DefaultInternalMetricsSourceName] = defaultInternalMetricsSource
		cfg.Sinks[DefaultInternalMetricsSinkName] = defaultInternalMetricsSink
	}
	if len(cfg.Sources) == 0 && len(cfg.Sinks) == 0 {
		cfg.PipelineConfig = defaultAggregatorPipelineConfig
		err := cfg.internal.addServicePort(&ServicePort{
			Port:         DefaultAggregatorSourcePort,
			Protocol:     corev1.ProtocolTCP,
			Namespace:    DefaultNamespace,
			SourceName:   DefaultInternalMetricsSourceName,
			PipelineName: DefaultPipelineName,
			ServiceName:  getServiceName("", params.AggregatorName, DefaultPipelineName),
		})
		if err != nil {
			return nil, err
		}
	}

	if err := resolvePendingSecrets(context.Background(), cfg, params.PipelineSecretGetter, pendingSecrets); err != nil {
		return nil, err
	}

	return cfg, nil
}

func (c *internalConfig) addSourceServicePort(value any, port ServicePort) error {
	address, _ := value.(string)
	_, number, err := net.SplitHostPort(address)
	if err != nil {
		return nil
	}
	port.Port, err = parsePort(number)
	if err != nil {
		return fmt.Errorf("failed to parse port %s: %w", number, err)
	}
	return c.addServicePort(&port)
}

func parsePort(port string) (int32, error) {
	p, err := strconv.ParseInt(port, 10, 32)
	if err != nil {
		return 0, err
	}
	if p < 0 || p > 65535 {
		return 0, errors.New("port out of range")
	}
	return int32(p), nil
}

func extractProtocol(opts map[string]any) corev1.Protocol {
	protocol := corev1.ProtocolTCP
	if val, ok := opts["mode"]; ok {
		if s, ok := val.(string); ok && strings.ToLower(s) == "udp" {
			return corev1.ProtocolUDP
		}
	}
	return protocol
}

func getServiceName(nameFromAnnotations, aggregatorName, pipelineName string) string {
	if nameFromAnnotations != "" {
		return nameFromAnnotations
	}
	return strcase.KebabCase(fmt.Sprintf("%s-aggregator-%s", aggregatorName, pipelineName))
}
