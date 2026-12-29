package api_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/jmelchio/vetlab/api"
	"github.com/jmelchio/vetlab/api/apifakes"
	"github.com/jmelchio/vetlab/model"
)

var _ = Describe("DiagnosticReportHandler", func() {
	var (
		handler   http.Handler
		reports   *apifakes.FakeDiagnosticReportService
		orgs      *apifakes.FakeVetOrgService
		users     *apifakes.FakeUserService
		customers *apifakes.FakeCustomerService
		recorder  *httptest.ResponseRecorder
		report    model.DiagnosticReport
	)

	BeforeEach(func() {
		reports = new(apifakes.FakeDiagnosticReportService)
		orgs = new(apifakes.FakeVetOrgService)
		users = new(apifakes.FakeUserService)
		customers = new(apifakes.FakeCustomerService)
		var err error
		handler, err = api.NewDiagnosticReportHandler(reports, orgs, users, customers)
		Expect(err).NotTo(HaveOccurred())
		recorder = httptest.NewRecorder()
		report = model.DiagnosticReport{RequestID: 7, VetOrgID: 11, UserID: 12, CustomerID: 13, ReportBody: "summary"}
		report.ID = 42
	})

	expectJSON := func(status int, value any) {
		expected, err := json.Marshal(value)
		Expect(err).NotTo(HaveOccurred())
		Expect(recorder.Code).To(Equal(status))
		Expect(recorder.Header().Get("Content-Type")).To(Equal("application/json"))
		Expect(recorder.Header().Get("Access-Control-Allow-Origin")).To(Equal("*"))
		Expect(recorder.Body.Bytes()).To(MatchJSON(expected))
	}

	get := func(path string) {
		handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/diagnosticreports/"+path, nil))
	}

	It("passes the submitted report and request context to the service and returns the stored report", func() {
		reports.SubmitDiagnosticReportReturns(&report, nil)
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		body := `{"request_id":7,"vet_org_id":11,"user_id":12,"customer_id":13,"report_body":"summary"}`
		req := httptest.NewRequestWithContext(ctx, http.MethodPost, "/diagnosticreports", strings.NewReader(body))
		handler.ServeHTTP(recorder, req)

		expectJSON(http.StatusCreated, report)
		Expect(reports.SubmitDiagnosticReportCallCount()).To(Equal(1))
		gotCtx, submitted := reports.SubmitDiagnosticReportArgsForCall(0)
		Expect(gotCtx).To(BeIdenticalTo(ctx))
		expected := report
		expected.ID = 0
		Expect(submitted).To(Equal(expected))
	})

	It("rejects a missing request body", func() {
		req, err := http.NewRequest(http.MethodPost, "/diagnosticreports", nil)
		Expect(err).NotTo(HaveOccurred())
		handler.ServeHTTP(recorder, req)
		Expect(recorder.Code).To(Equal(http.StatusBadRequest))
		Expect(recorder.Body.String()).To(Equal(api.EmptyBody + "\n"))
		Expect(reports.Invocations()).To(BeEmpty())
	})

	DescribeTable("rejects invalid submissions before calling the service", func(body string) {
		req := httptest.NewRequest(http.MethodPost, "/diagnosticreports", strings.NewReader(body))
		handler.ServeHTTP(recorder, req)
		Expect(recorder.Code).To(Equal(http.StatusBadRequest))
		Expect(reports.Invocations()).To(BeEmpty())
	},
		Entry("empty body", ""),
		Entry("null", "null"),
		Entry("malformed JSON", `{"request_id":`),
		Entry("unknown field", `{"request_id":7,"unexpected":1}`),
		Entry("multiple documents", `{"request_id":7} {}`),
		Entry("existing report ID", `{"request_id":7,"ID":42}`),
		Entry("client-supplied deletion time", `{"request_id":7,"DeletedAt":"2024-02-29T12:00:00Z"}`),
	)

	It("does not expose a submission failure to the client", func() {
		reports.SubmitDiagnosticReportReturns(nil, errors.New("database detail"))
		req := httptest.NewRequest(http.MethodPost, "/diagnosticreports", strings.NewReader(`{"request_id":7}`))
		handler.ServeHTTP(recorder, req)
		Expect(recorder.Code).To(Equal(http.StatusInternalServerError))
		Expect(recorder.Body.String()).To(Equal(api.UnableToSubmitDiagnosticReport + "\n"))
	})

	It("looks up a single report by its ID", func() {
		reports.FindReportByIDReturns(&report, nil)
		get("42")
		expectJSON(http.StatusOK, report)
		_, id := reports.FindReportByIDArgsForCall(0)
		Expect(id).To(Equal(report.ID))
	})

	It("looks up reports for the resolved veterinary practice", func() {
		org := model.VetOrg{City: "Victoria"}
		org.ID = report.VetOrgID
		orgs.FindVetOrgByIDReturns(&org, nil)
		reports.FindReportByVetOrgReturns([]model.DiagnosticReport{report}, nil)
		get("vetorg/11")
		expectJSON(http.StatusOK, []model.DiagnosticReport{report})
		_, id := orgs.FindVetOrgByIDArgsForCall(0)
		Expect(id).To(Equal(org.ID))
		_, got := reports.FindReportByVetOrgArgsForCall(0)
		Expect(got).To(Equal(org))
	})

	It("passes both dates and the resolved practice to the date range lookup", func() {
		org := model.VetOrg{City: "Victoria"}
		org.ID = report.VetOrgID
		orgs.FindVetOrgByIDReturns(&org, nil)
		reports.FindReportByDateRangeReturns([]model.DiagnosticReport{report}, nil)
		get("vetorg/11/start/20240229/end/20240302")
		expectJSON(http.StatusOK, []model.DiagnosticReport{report})
		_, id := orgs.FindVetOrgByIDArgsForCall(0)
		Expect(id).To(Equal(org.ID))
		_, start, end, got := reports.FindReportByDateRangeArgsForCall(0)
		Expect(start).To(Equal(time.Date(2024, 2, 29, 0, 0, 0, 0, time.UTC)))
		Expect(end).To(Equal(time.Date(2024, 3, 2, 0, 0, 0, 0, time.UTC)))
		Expect(got).To(Equal(org))
	})

	It("looks up reports for the resolved user", func() {
		user := model.User{FirstName: "Alex"}
		user.ID = report.UserID
		users.FindUserByIDReturns(&user, nil)
		reports.FindReportByUserReturns([]model.DiagnosticReport{report}, nil)
		get("user/12")
		expectJSON(http.StatusOK, []model.DiagnosticReport{report})
		_, id := users.FindUserByIDArgsForCall(0)
		Expect(id).To(Equal(user.ID))
		_, got := reports.FindReportByUserArgsForCall(0)
		Expect(got).To(Equal(user))
	})

	It("looks up reports for the resolved customer", func() {
		customer := model.Customer{FirstName: "Lee"}
		customer.ID = report.CustomerID
		customers.FindCustomerByIDReturns(&customer, nil)
		reports.FindReportByCustomerReturns([]model.DiagnosticReport{report}, nil)
		get("customer/13")
		expectJSON(http.StatusOK, []model.DiagnosticReport{report})
		_, id := customers.FindCustomerByIDArgsForCall(0)
		Expect(id).To(Equal(customer.ID))
		_, got := reports.FindReportByCustomerArgsForCall(0)
		Expect(got).To(Equal(customer))
	})

	It("returns an empty array when a successful list lookup returns no reports", func() {
		users.FindUserByIDReturns(&model.User{}, nil)
		reports.FindReportByUserReturns(nil, nil)
		get("user/12")
		expectJSON(http.StatusOK, []model.DiagnosticReport{})
		Expect(reports.FindReportByUserCallCount()).To(Equal(1))
	})

	DescribeTable("rejects invalid path parameters before service calls", func(path string) {
		get(path)
		Expect(recorder.Code).To(Equal(http.StatusBadRequest))
		Expect(recorder.Body.String()).To(Equal(api.UnableToParseParams + "\n"))
		Expect(reports.Invocations()).To(BeEmpty())
		Expect(orgs.Invocations()).To(BeEmpty())
		Expect(users.Invocations()).To(BeEmpty())
		Expect(customers.Invocations()).To(BeEmpty())
	},
		Entry("invalid report ID", "abc"),
		Entry("zero report ID", "0"),
		Entry("overflowing practice ID", "vetorg/4294967296"),
		Entry("invalid user ID", "user/-1"),
		Entry("invalid customer ID", "customer/abc"),
		Entry("invalid practice for date range", "vetorg/abc/start/20240229/end/20240302"),
		Entry("invalid start date", "vetorg/11/start/20230229/end/20240302"),
		Entry("invalid end date", "vetorg/11/start/20240229/end/invalid"),
		Entry("reversed range", "vetorg/11/start/20240302/end/20240229"),
	)

	DescribeTable("stops when a related record cannot be found", func(path, message string) {
		missing := errors.New("not found")
		orgs.FindVetOrgByIDReturns(nil, missing)
		users.FindUserByIDReturns(nil, missing)
		customers.FindCustomerByIDReturns(nil, missing)
		get(path)
		Expect(recorder.Code).To(Equal(http.StatusNotFound))
		Expect(recorder.Body.String()).To(Equal(message + "\n"))
		Expect(reports.Invocations()).To(BeEmpty())
	},
		Entry("practice", "vetorg/11", api.ErrorFetchingVetOrg),
		Entry("practice for date range", "vetorg/11/start/20240229/end/20240302", api.ErrorFetchingVetOrg),
		Entry("user", "user/12", api.ErrorFetchingUser),
		Entry("customer", "customer/13", api.ErrorFetchingCustomer),
	)

	DescribeTable("returns 404 when reports cannot be found", func(path string) {
		orgs.FindVetOrgByIDReturns(&model.VetOrg{}, nil)
		users.FindUserByIDReturns(&model.User{}, nil)
		customers.FindCustomerByIDReturns(&model.Customer{}, nil)
		missing := errors.New("not found")
		reports.FindReportByIDReturns(nil, missing)
		reports.FindReportByVetOrgReturns(nil, missing)
		reports.FindReportByDateRangeReturns(nil, missing)
		reports.FindReportByUserReturns(nil, missing)
		reports.FindReportByCustomerReturns(nil, missing)
		get(path)
		Expect(recorder.Code).To(Equal(http.StatusNotFound))
		Expect(recorder.Body.String()).To(Equal(api.ErrorFetchingDiagnosticReports + "\n"))
	},
		Entry("report ID", "42"),
		Entry("practice", "vetorg/11"),
		Entry("date range", "vetorg/11/start/20240229/end/20240229"),
		Entry("user", "user/12"),
		Entry("customer", "customer/13"),
	)
})
