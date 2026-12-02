package telemetry

import "testing"

func TestMetricName(t *testing.T) {
	if got := MetricName("http_requests"); got != "app_http_requests" {
		t.Errorf("default = %q", got)
	}
	SetMetricPrefix("shop")
	t.Cleanup(func() { SetMetricPrefix("app") })
	if got := MetricName("http_requests"); got != "shop_http_requests" {
		t.Errorf("after SetMetricPrefix = %q", got)
	}
}

func TestSetMetricPrefixRejectsInvalid(t *testing.T) {
	for _, prefix := range []string{"", "Shop", "1shop", "shop-x"} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("SetMetricPrefix(%q) did not panic", prefix)
				}
			}()
			SetMetricPrefix(prefix)
		}()
	}
}
