package consultationshttp_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	consultationshttp "learnflow_backend/internal/consultations/transport/http"
	"learnflow_backend/internal/shared/testutil"

	"github.com/justinas/alice"
	. "github.com/smartystreets/goconvey/convey"
)

// taggedChain answers 204 with its name in X-Chain and never reaches the handler, so a request shows which chain a route got.
func taggedChain(name string) alice.Chain {
	return alice.New(func(http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("X-Chain", name)
			w.WriteHeader(http.StatusNoContent)
		})
	})
}

func TestRoutesUseTheRightChain(t *testing.T) {
	Convey("Given the routes registered with a distinct chain per audience", t, func() {
		mux := http.NewServeMux()
		consultationshttp.NewHTTPHandler(&mockService{}, testutil.NewTestLogger()).
			RegisterRoutes(mux, taggedChain("user"), taggedChain("admin"), taggedChain("only_admin"))

		chainOf := func(method, path string) string {
			return testutil.ServeHTTP(mux, httptest.NewRequestWithContext(context.Background(), method, path, http.NoBody)).Header().Get("X-Chain")
		}
		id := "/" + bookingUUID

		Convey("Client routes use the user chain", func() {
			So(chainOf(http.MethodGet, "/v1/consultations/consultants"), ShouldEqual, "user")
			So(chainOf(http.MethodGet, "/v1/consultations/slots"), ShouldEqual, "user")
			So(chainOf(http.MethodPatch, "/v1/consultations/briefs"+id), ShouldEqual, "user")
			So(chainOf(http.MethodPost, "/v1/consultations/bookings"), ShouldEqual, "user")
			So(chainOf(http.MethodPatch, "/v1/consultations/bookings"+id), ShouldEqual, "user")
			So(chainOf(http.MethodPut, "/v1/consultations/bookings"+id+"/cancel"), ShouldEqual, "user")
			So(chainOf(http.MethodGet, "/v1/consultations/bookings"), ShouldEqual, "user")
		})

		Convey("Admin and subadmin routes use the admin chain", func() {
			So(chainOf(http.MethodGet, "/v1/admin/consultations/slots"), ShouldEqual, "admin")
			So(chainOf(http.MethodPatch, "/v1/admin/consultations/slots"), ShouldEqual, "admin")
			So(chainOf(http.MethodPost, "/v1/admin/consultations/briefs"+id+"/notes"), ShouldEqual, "admin")
			So(chainOf(http.MethodPost, "/v1/admin/consultations/bookings"), ShouldEqual, "admin")
			So(chainOf(http.MethodPost, "/v1/admin/consultations/bookings"+id+"/notes"), ShouldEqual, "admin")
		})

		Convey("Confirming, cancelling, completing and marking a no-show are admin-only", func() {
			So(chainOf(http.MethodPost, "/v1/admin/consultations/bookings/all"), ShouldEqual, "only_admin")
			So(chainOf(http.MethodPut, "/v1/admin/consultations/bookings"+id+"/cancel"), ShouldEqual, "only_admin")
			So(chainOf(http.MethodPut, "/v1/consultations/bookings"+id+"/confirm"), ShouldEqual, "only_admin")
			So(chainOf(http.MethodPut, "/v1/consultations/bookings"+id+"/complete"), ShouldEqual, "only_admin")
			So(chainOf(http.MethodPut, "/v1/consultations/bookings"+id+"/no_show"), ShouldEqual, "only_admin")
		})
	})
}
