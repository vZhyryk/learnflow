package metrics

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/prometheus/client_golang/prometheus"
	. "github.com/smartystreets/goconvey/convey"
)

// captureRegisterer records the names of the metrics registered with it instead of registering them.
type captureRegisterer struct {
	names map[string]bool
}

var fqNameRe = regexp.MustCompile(`fqName: "([^"]+)"`)

func (c *captureRegisterer) Register(col prometheus.Collector) error {
	ch := make(chan *prometheus.Desc, 64)
	go func() {
		col.Describe(ch)
		close(ch)
	}()
	for d := range ch {
		if m := fqNameRe.FindStringSubmatch(d.String()); m != nil {
			c.names[m[1]] = true
		}
	}

	return nil
}

func (c *captureRegisterer) MustRegister(cols ...prometheus.Collector) {
	for _, col := range cols {
		_ = c.Register(col) //nolint:errcheck // Register above never fails
	}
}

func (c *captureRegisterer) Unregister(prometheus.Collector) bool { return true }

// exportedMetricNames lists every metric name the API and the worker register.
func exportedMetricNames() map[string]bool {
	c := &captureRegisterer{names: map[string]bool{}}

	NewWorkerMetrics(c)
	NewHTTPMetrics(c)
	NewSocketMetrics(c)
	NewBacklogCollector(c, nil, nil, nil, nil)
	NewBusinessCollector(c, nil, "", nil)
	RegisterDBMetrics(c, nil)
	RegisterRedisPoolMetrics(c, nil)

	return c.names
}

var (
	selectorRe   = regexp.MustCompile(`\{[^}]*\}`)
	groupingRe   = regexp.MustCompile(`\b(?:by|without|on|ignoring|group_left|group_right)\s*\([^)]*\)`)
	identifierRe = regexp.MustCompile(`[a-zA-Z_:][a-zA-Z0-9_:]*`)
	histSuffixRe = regexp.MustCompile(`_(?:bucket|sum|count)$`)
	exprLineRe   = regexp.MustCompile(`(?m)^\s*(?:-\s*)?expr:\s*(.+)$`)
)

// usedMetricNames returns the metric names a PromQL expression refers to: the identifiers that are neither functions
// (followed by "("), nor label names (inside selectors and grouping clauses), nor keywords.
func usedMetricNames(expr string) []string {
	expr = selectorRe.ReplaceAllString(expr, "")
	expr = groupingRe.ReplaceAllString(expr, "")
	expr = regexp.MustCompile(`"[^"]*"`).ReplaceAllString(expr, "")

	var names []string
	for _, loc := range identifierRe.FindAllStringIndex(expr, -1) {
		word := expr[loc[0]:loc[1]]
		if strings.HasPrefix(strings.TrimLeft(expr[loc[1]:], " "), "(") {
			continue
		}
		if word == "up" || strings.Contains(word, "_") {
			names = append(names, word)
		}
	}

	return names
}

func isKnownMetric(name string, exported map[string]bool) bool {
	if exported[name] || exported[histSuffixRe.ReplaceAllString(name, "")] {
		return true
	}
	for _, prefix := range []string{"go_", "process_", "container_"} {
		if strings.HasPrefix(name, prefix) {
			return true
		}
	}

	return name == "up"
}

func dashboardExprs(t *testing.T, path string) []string {
	t.Helper()

	data, err := os.ReadFile(path) //nolint:gosec // test reads the dashboards of this repository
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}

	var doc struct {
		Panels []struct {
			Targets []struct {
				Expr string `json:"expr"`
			} `json:"targets"`
		} `json:"panels"`
	}
	if err = json.Unmarshal(data, &doc); err != nil {
		t.Fatalf("parse %s: %v", path, err)
	}

	var exprs []string
	for _, p := range doc.Panels {
		for _, target := range p.Targets {
			exprs = append(exprs, target.Expr)
		}
	}

	return exprs
}

func TestUsedMetricNames(t *testing.T) {
	Convey("Given PromQL expressions", t, func() {
		Convey("Only metric names are found, not functions, labels, keywords or numbers", func() {
			So(usedMetricNames(`histogram_quantile(0.95, sum by (le, worker) (rate(worker_process_duration_seconds_bucket{worker="x"}[5m])))`), ShouldResemble, []string{"worker_process_duration_seconds_bucket"})
			So(usedMetricNames(`time() - max by (task) (job_last_success_timestamp_seconds{task=~"A|B"}) > 600`), ShouldResemble, []string{"job_last_success_timestamp_seconds"})
			So(usedMetricNames(`up{job="api"} == 0`), ShouldResemble, []string{"up"})
			So(usedMetricNames(`max by (queue) (queue_length) > 50 and deriv(max by (queue) (queue_length)[10m:1m]) > 0`), ShouldResemble, []string{"queue_length", "queue_length"})
		})
	})
}

// unknownMetrics returns the metric names the expressions use that no process exports.
func unknownMetrics(exprs []string, exported map[string]bool) []string {
	var unknown []string
	for _, expr := range exprs {
		for _, name := range usedMetricNames(expr) {
			if !isKnownMetric(name, exported) {
				unknown = append(unknown, name+" in "+expr)
			}
		}
	}

	return unknown
}

func TestExportedMetricsCatalog(t *testing.T) {
	Convey("Given the exported metrics of the API and the worker", t, func() {
		exported := exportedMetricNames()

		for _, name := range []string{"worker_messages_total", "http_requests_total", "db_total_connections", "redis_pool_hits_total", "queue_length", "business_bookings", "metrics_collect_errors_total"} {
			So(exported[name], ShouldBeTrue)
		}
	})
}

func TestDashboardsUseOnlyExportedMetrics(t *testing.T) {
	Convey("Given the Grafana dashboards", t, func() {
		paths, err := filepath.Glob(filepath.Join("..", "..", "..", "..", "infrastructure", "grafana", "dashboards", "*.json"))
		So(err, ShouldBeNil)
		So(paths, ShouldNotBeEmpty)

		Convey("Every query refers only to metrics that exist", func() {
			for _, path := range paths {
				So(unknownMetrics(dashboardExprs(t, path), exportedMetricNames()), ShouldBeEmpty)
			}
		})
	})
}

func TestAlertRulesUseOnlyExportedMetrics(t *testing.T) {
	Convey("Given the Prometheus alert rules", t, func() {
		data, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "infrastructure", "prometheus", "rules", "learnflow.yml")) //nolint:gosec // test reads the alert rules of this repository
		So(err, ShouldBeNil)

		matches := exprLineRe.FindAllStringSubmatch(string(data), -1)
		exprs := make([]string, 0, len(matches))
		blockScalars := []string{}
		for _, m := range matches {
			exprs = append(exprs, m[1])
			if strings.HasPrefix(m[1], "|") || strings.HasPrefix(m[1], ">") {
				blockScalars = append(blockScalars, m[1])
			}
		}

		Convey("Every expression is a single line, which the check below can read", func() {
			So(blockScalars, ShouldBeEmpty)
		})

		Convey("Every expression refers only to metrics that exist", func() {
			So(exprs, ShouldNotBeEmpty)
			So(unknownMetrics(exprs, exportedMetricNames()), ShouldBeEmpty)
		})
	})
}
