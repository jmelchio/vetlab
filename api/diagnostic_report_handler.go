package api

import (
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/tedsuo/rata"

	"github.com/jmelchio/vetlab/model"
)

// DiagnosticReportServer handles reports using the same lookups as diagnostic requests.
type DiagnosticReportServer struct {
	DiagnosticReportService DiagnosticReportService
	VetOrgService           VetOrgService
	UserService             UserService
	CustomerService         CustomerService
}

// Route names and error messages for diagnostic reports.
const (
	SubmitDiagnosticReport                  = "submit_diagnostic_report"
	DiagnosticReportByID                    = "diagnostic_report_by_id"
	DiagnosticReportsByVetOrgID             = "diagnostic_reports_by_vetorg_id"
	DiagnosticReportsByVetOrgIDAndDateRange = "diagnostic_reports_by_vetorg_id_and_date_range"
	DiagnosticReportsByUserID               = "diagnostic_reports_by_user_id"
	DiagnosticReportsByCustomerID           = "diagnostic_reports_by_customer_id"

	UnableToSubmitDiagnosticReport = "unable to submit diagnostic report"
	ErrorFetchingDiagnosticReports = "error occurred attempting to retrieve diagnostic report(s)"
)

// DiagnosticReportRoutes mirrors the diagnostic request routes for completed reports.
var DiagnosticReportRoutes = rata.Routes{
	{Path: "/diagnosticreports", Method: rata.POST, Name: SubmitDiagnosticReport},
	{Path: "/diagnosticreports/:report_id", Method: rata.GET, Name: DiagnosticReportByID},
	{Path: "/diagnosticreports/vetorg/:vetorg_id", Method: rata.GET, Name: DiagnosticReportsByVetOrgID},
	{Path: "/diagnosticreports/vetorg/:vetorg_id/start/:start_date/end/:end_date", Method: rata.GET, Name: DiagnosticReportsByVetOrgIDAndDateRange},
	{Path: "/diagnosticreports/user/:user_id", Method: rata.GET, Name: DiagnosticReportsByUserID},
	{Path: "/diagnosticreports/customer/:customer_id", Method: rata.GET, Name: DiagnosticReportsByCustomerID},
}

// NewDiagnosticReportHandler builds the HTTP handler for submitting and finding reports.
func NewDiagnosticReportHandler(
	reports DiagnosticReportService,
	orgs VetOrgService,
	users UserService,
	customers CustomerService,
) (http.Handler, error) {
	server := &DiagnosticReportServer{
		DiagnosticReportService: reports,
		VetOrgService:           orgs,
		UserService:             users,
		CustomerService:         customers,
	}
	handlers := rata.Handlers{
		SubmitDiagnosticReport:                  openCors(http.HandlerFunc(server.SubmitDiagnosticReport), "*"),
		DiagnosticReportByID:                    openCors(http.HandlerFunc(server.FindDiagnosticReport), "*"),
		DiagnosticReportsByVetOrgID:             openCors(http.HandlerFunc(server.FindDiagnosticReportsByVetOrg), "*"),
		DiagnosticReportsByVetOrgIDAndDateRange: openCors(http.HandlerFunc(server.FindDiagnosticReportsByDateRange), "*"),
		DiagnosticReportsByUserID:               openCors(http.HandlerFunc(server.FindDiagnosticReportsByUser), "*"),
		DiagnosticReportsByCustomerID:           openCors(http.HandlerFunc(server.FindDiagnosticReportsByCustomer), "*"),
	}
	return rata.NewRouter(DiagnosticReportRoutes, handlers)
}

// SubmitDiagnosticReport accepts a single JSON report and returns the stored record.
func (s *DiagnosticReportServer) SubmitDiagnosticReport(w http.ResponseWriter, r *http.Request) {
	if r.Body == nil {
		http.Error(w, EmptyBody, http.StatusBadRequest)
		return
	}
	defer r.Body.Close()

	var report *model.DiagnosticReport
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	err := dec.Decode(&report)
	if err == io.EOF {
		http.Error(w, EmptyBody, http.StatusBadRequest)
		return
	}
	if err != nil || report == nil || dec.Decode(&struct{}{}) != io.EOF {
		http.Error(w, InvalidBody, http.StatusBadRequest)
		return
	}
	// The database assigns the ID and timestamps when a report is created.
	if report.ID != 0 || !report.CreatedAt.IsZero() || !report.UpdatedAt.IsZero() || report.DeletedAt.Valid {
		http.Error(w, InvalidBody, http.StatusBadRequest)
		return
	}

	created, err := s.DiagnosticReportService.SubmitDiagnosticReport(r.Context(), *report)
	if err != nil || created == nil {
		http.Error(w, UnableToSubmitDiagnosticReport, http.StatusInternalServerError)
		return
	}
	writeJSONResponse(w, http.StatusCreated, created)
}

func reportPathID(w http.ResponseWriter, r *http.Request, param string) (uint, bool) {
	id, err := strconv.ParseUint(rata.Param(r, param), 10, 32)
	if err != nil || id == 0 {
		http.Error(w, UnableToParseParams, http.StatusBadRequest)
		return 0, false
	}
	return uint(id), true
}

// FindDiagnosticReport looks up one report by ID.
func (s *DiagnosticReportServer) FindDiagnosticReport(w http.ResponseWriter, r *http.Request) {
	id, ok := reportPathID(w, r, "report_id")
	if !ok {
		return
	}
	report, err := s.DiagnosticReportService.FindReportByID(r.Context(), id)
	if err != nil || report == nil {
		http.Error(w, ErrorFetchingDiagnosticReports, http.StatusNotFound)
		return
	}
	writeJSONResponse(w, http.StatusOK, report)
}

func (s *DiagnosticReportServer) reportVetOrg(w http.ResponseWriter, r *http.Request) *model.VetOrg {
	id, ok := reportPathID(w, r, "vetorg_id")
	if !ok {
		return nil
	}
	org, err := s.VetOrgService.FindVetOrgByID(r.Context(), id)
	if err != nil || org == nil {
		http.Error(w, ErrorFetchingVetOrg, http.StatusNotFound)
		return nil
	}
	return org
}

// FindDiagnosticReportsByVetOrg lists reports for a veterinary practice.
func (s *DiagnosticReportServer) FindDiagnosticReportsByVetOrg(w http.ResponseWriter, r *http.Request) {
	org := s.reportVetOrg(w, r)
	if org == nil {
		return
	}
	reports, err := s.DiagnosticReportService.FindReportByVetOrg(r.Context(), *org)
	writeReportList(w, reports, err)
}

// FindDiagnosticReportsByDateRange filters a practice's reports by YYYYMMDD dates.
func (s *DiagnosticReportServer) FindDiagnosticReportsByDateRange(w http.ResponseWriter, r *http.Request) {
	const layout = "20060102"
	start, startErr := time.Parse(layout, rata.Param(r, "start_date"))
	end, endErr := time.Parse(layout, rata.Param(r, "end_date"))
	if startErr != nil || endErr != nil || end.Before(start) {
		http.Error(w, UnableToParseParams, http.StatusBadRequest)
		return
	}
	org := s.reportVetOrg(w, r)
	if org == nil {
		return
	}
	reports, err := s.DiagnosticReportService.FindReportByDateRange(r.Context(), start, end, *org)
	writeReportList(w, reports, err)
}

// FindDiagnosticReportsByUser lists reports for a user.
func (s *DiagnosticReportServer) FindDiagnosticReportsByUser(w http.ResponseWriter, r *http.Request) {
	id, ok := reportPathID(w, r, "user_id")
	if !ok {
		return
	}
	user, err := s.UserService.FindUserByID(r.Context(), id)
	if err != nil || user == nil {
		http.Error(w, ErrorFetchingUser, http.StatusNotFound)
		return
	}
	reports, err := s.DiagnosticReportService.FindReportByUser(r.Context(), *user)
	writeReportList(w, reports, err)
}

// FindDiagnosticReportsByCustomer lists reports for a customer.
func (s *DiagnosticReportServer) FindDiagnosticReportsByCustomer(w http.ResponseWriter, r *http.Request) {
	id, ok := reportPathID(w, r, "customer_id")
	if !ok {
		return
	}
	customer, err := s.CustomerService.FindCustomerByID(r.Context(), id)
	if err != nil || customer == nil {
		http.Error(w, ErrorFetchingCustomer, http.StatusNotFound)
		return
	}
	reports, err := s.DiagnosticReportService.FindReportByCustomer(r.Context(), *customer)
	writeReportList(w, reports, err)
}

func writeReportList(w http.ResponseWriter, reports []model.DiagnosticReport, err error) {
	if err != nil {
		http.Error(w, ErrorFetchingDiagnosticReports, http.StatusNotFound)
		return
	}
	if reports == nil {
		reports = []model.DiagnosticReport{}
	}
	writeJSONResponse(w, http.StatusOK, reports)
}
