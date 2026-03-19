package merger

import (
	"bytes"
	"fmt"
	"io"
	"strings"

	dto "github.com/prometheus/client_model/go"
	"github.com/prometheus/common/expfmt"

	"github.com/prometron/prometron/scraper"
)

// Merge combines multiple scrape results into a single Prometheus exposition
// text, deduplicating HELP/TYPE lines and injecting container/job/extra labels.
func Merge(results []scraper.Result, extraLabels map[string]string) ([]byte, error) {
	// Track which metric families we've already written HELP/TYPE for.
	seenHelp := make(map[string]bool)
	seenType := make(map[string]bool)

	var buf bytes.Buffer

	for _, r := range results {
		if !r.Healthy || len(r.Body) == 0 {
			continue
		}

		families, err := parseMetrics(r.Body)
		if err != nil {
			// Skip unparseable results rather than failing the whole response.
			continue
		}

		// Use container name as instance if available, otherwise fall back to address.
		instance := r.Instance
		if instance == "" {
			instance = r.Address
		}

		for _, mf := range families {
			name := mf.GetName()

			// Write HELP once per metric family name.
			if !seenHelp[name] && mf.Help != nil {
				fmt.Fprintf(&buf, "# HELP %s %s\n", name, mf.GetHelp())
				seenHelp[name] = true
			}

			// Write TYPE once per metric family name.
			if !seenType[name] && mf.Type != nil {
				fmt.Fprintf(&buf, "# TYPE %s %s\n", name, strings.ToLower(mf.GetType().String()))
				seenType[name] = true
			}

			// Write each metric sample with injected labels.
			for _, m := range mf.Metric {
				injectLabels(m, r.JobName, instance, extraLabels)
				line, err := formatMetric(name, mf.GetType(), m)
				if err != nil {
					continue
				}
				buf.WriteString(line)
			}
		}
	}

	return buf.Bytes(), nil
}

// parseMetrics parses Prometheus exposition format into metric families.
func parseMetrics(data []byte) (map[string]*dto.MetricFamily, error) {
	var parser expfmt.TextParser
	families, err := parser.TextToMetricFamilies(bytes.NewReader(data))
	if err != nil && len(families) == 0 {
		return nil, err
	}
	return families, nil
}

// injectLabels adds container, job, and extra labels to a metric.
func injectLabels(m *dto.Metric, job, instance string, extra map[string]string) {
	labels := m.Label

	// Build new label set: extra labels first, then job, then instance.
	// Existing labels are preserved; we prepend ours.
	newLabels := make([]*dto.LabelPair, 0, len(labels)+len(extra)+2)

	// extra labels
	for k, v := range extra {
		k, v := k, v
		newLabels = append(newLabels, &dto.LabelPair{
			Name:  &k,
			Value: &v,
		})
	}

	// job
	jobKey := "job"
	newLabels = append(newLabels, &dto.LabelPair{Name: &jobKey, Value: &job})

	// container
	instKey := "container"
	newLabels = append(newLabels, &dto.LabelPair{Name: &instKey, Value: &instance})

	// original labels
	newLabels = append(newLabels, labels...)
	m.Label = newLabels
}

// formatMetric serialises a single metric line in text exposition format.
func formatMetric(name string, mtype dto.MetricType, m *dto.Metric) (string, error) {
	var buf bytes.Buffer
	// Use expfmt to write a single-metric family.
	mf := &dto.MetricFamily{
		Name:   &name,
		Type:   &mtype,
		Metric: []*dto.Metric{m},
	}
	enc := expfmt.NewEncoder(&buf, expfmt.NewFormat(expfmt.TypeTextPlain))
	if err := enc.Encode(mf); err != nil {
		return "", err
	}
	// Strip the HELP/TYPE lines that the encoder adds — we handle those ourselves.
	lines := strings.Split(buf.String(), "\n")
	var out []string
	for _, l := range lines {
		if strings.HasPrefix(l, "# HELP") || strings.HasPrefix(l, "# TYPE") {
			continue
		}
		out = append(out, l)
	}
	return strings.Join(out, "\n"), nil
}

// MergeWriter writes merged metrics to w.
func MergeWriter(w io.Writer, results []scraper.Result, extraLabels map[string]string) error {
	data, err := Merge(results, extraLabels)
	if err != nil {
		return err
	}
	_, err = w.Write(data)
	return err
}
