// Package apierrors is the error catalogue of the API: the single source of every status_code and
// status_name a client can see, and the one error writer that puts every error (the base's and the
// handlers') into the agreed shape. `go generate ./...` writes the catalogue to
// service/api/error-catalogue.json for clients.
package apierrors

import (
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
)

// Entry is one error of the catalogue.
type Entry struct {
	// Code is the stable status_code.
	Code int
	// Name is the stable status_name, upper snake case. Its lower-case form is the reason
	// (httpx.Problem.Reason) the error is written with.
	Name string
	// HTTP is the HTTP status the error is answered with.
	HTTP int
	// Message is English, for developers; clients translate from Name.
	Message string
}

// Reason is the httpx reason of the entry: its name in lower case (e.g. "invalid_token").
func (e Entry) Reason() string { return strings.ToLower(e.Name) }

// Range is a block of codes owned by one area.
type Range struct {
	From, To int
	Area     string
	Note     string
}

// Ranges are the agreed code blocks (D-27). An entry outside its area's range fails at startup.
var Ranges = []Range{
	{1000, 1999, "platform", "Generic outcomes are 1000 + the HTTP status; 1001-1099 are specific platform errors."},
	{1100, 1199, "ai", "internal/platform/ai: the AI gateway and its providers."},
	{1200, 1299, "cvdoc", "internal/platform/cvdoc: CV rendering (HTML, PDF through the renderer, DOCX)."},
	{2000, 2999, "identity", "The owner, personal access tokens, local-owner mode."},
	{3000, 3999, "candidate", "Main CV, application profile, CV import, improvement suggestions."},
	{4000, 4999, "jobs", "Job listings, application tracker."},
	{5000, 5999, "tailoring", "Tailored CVs, match analysis, cover letters, exports."},
	{6000, 6999, "autofill", "Form-fill planning, answer library."},
	{7000, 7999, "inbox", "The in-app inbox: the routes over the shared base's notifications (D-31)."},
	{8000, 8999, "listings", "Discovered job board postings, scraped sources, search profile, and CV term suggestions."},
	{9000, 9999, "alerts", "Job alert filters, matched listing inbox, and Discord webhook delivery."},
}

var (
	catalogue   []Entry
	namePattern = regexp.MustCompile(`^[A-Z][A-Z0-9_]*$`)
)

// define adds an entry to the catalogue; a duplicate code or name, or a malformed one, panics at
// package initialisation, so a broken catalogue never starts.
func define(code int, name string, status int, message string) Entry {
	e := Entry{Code: code, Name: name, HTTP: status, Message: message}
	if !namePattern.MatchString(name) {
		panic(fmt.Sprintf("apierrors: %d has a name that is not upper snake case: %q", code, name))
	}
	if http.StatusText(status) == "" {
		panic(fmt.Sprintf("apierrors: %s has an unknown HTTP status %d", name, status))
	}
	for _, other := range catalogue {
		if other.Code == code || other.Name == name {
			panic(fmt.Sprintf("apierrors: %d %s collides with %d %s", code, name, other.Code, other.Name))
		}
	}
	catalogue = append(catalogue, e)
	return e
}

// The catalogue. Shared file: add entries in your area's block, never renumber or rename one.
var (
	// Platform, generic outcomes: 1000 + the HTTP status.

	BadRequest       = define(1400, "BAD_REQUEST", http.StatusBadRequest, "Bad request")
	Unauthorized     = define(1401, "UNAUTHORIZED", http.StatusUnauthorized, "Unauthorized")
	Forbidden        = define(1403, "FORBIDDEN", http.StatusForbidden, "Forbidden")
	NotFound         = define(1404, "NOT_FOUND", http.StatusNotFound, "Not found")
	MethodNotAllowed = define(1405, "METHOD_NOT_ALLOWED", http.StatusMethodNotAllowed, "Method not allowed")
	Conflict         = define(1409, "CONFLICT", http.StatusConflict, "Conflict")
	Gone             = define(1410, "GONE", http.StatusGone, "Gone")
	PayloadTooLarge  = define(1413, "PAYLOAD_TOO_LARGE", http.StatusRequestEntityTooLarge, "Request body too large")
	TooManyRequests  = define(1429, "TOO_MANY_REQUESTS", http.StatusTooManyRequests, "Too many requests")
	Internal         = define(1500, "INTERNAL", http.StatusInternalServerError, "Internal server error")
	NotImplemented   = define(1501, "NOT_IMPLEMENTED", http.StatusNotImplemented, "Not implemented")
	Unavailable      = define(1503, "UNAVAILABLE", http.StatusServiceUnavailable, "The service is unavailable, try again later")

	// Platform, specific errors: 1001-1099 (also every specific reason the shared base writes).

	ValidationFailed           = define(1001, "VALIDATION_FAILED", http.StatusBadRequest, "The request does not match the API")
	LoginRequired              = define(1002, "LOGIN_REQUIRED", http.StatusUnauthorized, "Sign-in is required")
	InvalidAuthorizationHeader = define(1003, "INVALID_AUTHORIZATION_HEADER", http.StatusUnauthorized, "The Authorization header is not 'Bearer <token>'")
	InvalidToken               = define(1004, "INVALID_TOKEN", http.StatusUnauthorized, "The bearer token is not valid")
	SessionEnded               = define(1005, "SESSION_ENDED", http.StatusUnauthorized, "The session has ended")
	SessionCheckUnavailable    = define(1006, "SESSION_CHECK_UNAVAILABLE", http.StatusServiceUnavailable, "The session could not be checked, try again later")
	PermissionMissing          = define(1007, "PERMISSION_MISSING", http.StatusForbidden, "A permission is missing")
	FeatureDisabled            = define(1008, "FEATURE_DISABLED", http.StatusNotFound, "The feature is switched off")
	LimitReached               = define(1009, "LIMIT_REACHED", http.StatusConflict, "A limit is reached")

	// AI platform: 1100-1199 (internal/platform/ai). Each names what the owner can do about it.

	AINotConfigured  = define(1101, "AI_NOT_CONFIGURED", http.StatusServiceUnavailable, "No AI provider is configured: add an API key and restart")
	AIProviderFailed = define(1102, "AI_PROVIDER_FAILED", http.StatusBadGateway, "The AI provider failed to answer, try again later")
	AIRateLimited    = define(1103, "AI_RATE_LIMITED", http.StatusServiceUnavailable, "The AI provider is rate limiting or overloaded, try again later")
	AITimeout        = define(1104, "AI_TIMEOUT", http.StatusGatewayTimeout, "The AI provider did not answer in time")
	AIOutputInvalid  = define(1105, "AI_OUTPUT_INVALID", http.StatusBadGateway, "The AI answer did not have the expected shape")
	AIInputTooLarge  = define(1106, "AI_INPUT_TOO_LARGE", http.StatusRequestEntityTooLarge, "The text is too long for the AI provider")
	AIKeyRejected    = define(1107, "AI_KEY_REJECTED", http.StatusBadGateway, "The AI provider refused the configured API key")
	AIQuotaExhausted = define(1108, "AI_QUOTA_EXHAUSTED", http.StatusBadGateway, "The AI provider account has no quota or credit left")
	AIRefused        = define(1109, "AI_REFUSED", http.StatusUnprocessableEntity, "The AI provider declined to answer this input")

	// CV rendering: 1200-1299 (internal/platform/cvdoc).

	RenderUnavailable = define(1201, "RENDER_UNAVAILABLE", http.StatusServiceUnavailable, "The PDF renderer cannot be reached, try again later")
	RenderFailed      = define(1202, "RENDER_FAILED", http.StatusBadGateway, "The PDF renderer failed to render the CV")
	RenderTimeout     = define(1203, "RENDER_TIMEOUT", http.StatusGatewayTimeout, "The PDF renderer did not answer in time")

	// identity: 2000-2999.

	OriginNotAllowed   = define(2001, "ORIGIN_NOT_ALLOWED", http.StatusForbidden, "Requests from this origin may not change data")
	AccessTokenInvalid = define(2002, "ACCESS_TOKEN_INVALID", http.StatusUnauthorized, "The personal access token is not valid")
	TokenNotFound      = define(2003, "TOKEN_NOT_FOUND", http.StatusNotFound, "No such personal access token")

	// candidate: 3000-3999.

	CvRevisionConflict = define(3001, "CV_REVISION_CONFLICT", http.StatusConflict, "The CV was changed since it was loaded")
	CvRevisionNotFound = define(3002, "CV_REVISION_NOT_FOUND", http.StatusNotFound, "No such revision of the CV")
	CvPhotoNotFound    = define(3003, "CV_PHOTO_NOT_FOUND", http.StatusNotFound, "The CV has no photo")
	CvPhotoUnsupported = define(3004, "CV_PHOTO_UNSUPPORTED", http.StatusUnsupportedMediaType, "The photo must be a JPEG, PNG or WebP image")
	CvPhotoTooLarge    = define(3005, "CV_PHOTO_TOO_LARGE", http.StatusRequestEntityTooLarge, "The photo is too large")
	CvPhotoInvalid     = define(3006, "CV_PHOTO_INVALID", http.StatusBadRequest, "The photo could not be read as an image")

	// candidate, CV import and improvement suggestions.

	CvImportUnsupported       = define(3007, "CV_IMPORT_UNSUPPORTED", http.StatusUnsupportedMediaType, "The file must be a PDF, a DOCX or a JSON Resume")
	CvImportTooLarge          = define(3008, "CV_IMPORT_TOO_LARGE", http.StatusRequestEntityTooLarge, "The CV file is larger than 10 MB")
	CvImportUnreadable        = define(3009, "CV_IMPORT_UNREADABLE", http.StatusUnprocessableEntity, "The CV file could not be read")
	CvImportNoText            = define(3010, "CV_IMPORT_NO_TEXT", http.StatusUnprocessableEntity, "The file has no text to import")
	CvImportNotFound          = define(3011, "CV_IMPORT_NOT_FOUND", http.StatusNotFound, "No such CV import")
	CvImportNotReady          = define(3012, "CV_IMPORT_NOT_READY", http.StatusConflict, "The import is not ready to be applied")
	CvImportClosed            = define(3013, "CV_IMPORT_CLOSED", http.StatusConflict, "The import was applied or discarded already")
	CvSuggestionsNotFound     = define(3014, "CV_SUGGESTIONS_NOT_FOUND", http.StatusNotFound, "No such improvement suggestion")
	CvSuggestionClosed        = define(3015, "CV_SUGGESTION_CLOSED", http.StatusConflict, "The suggestion was accepted or dismissed already")
	CvSuggestionOutdated      = define(3016, "CV_SUGGESTION_OUTDATED", http.StatusConflict, "The CV no longer has the text this suggestion is about")
	CvSuggestionPlaceholder   = define(3017, "CV_SUGGESTION_PLACEHOLDER", http.StatusUnprocessableEntity, "Fill in the placeholders of the proposal first")
	CvSuggestionNotApplicable = define(3018, "CV_SUGGESTION_NOT_APPLICABLE", http.StatusUnprocessableEntity, "The suggestion has no single text field to write")

	// candidate, LinkedIn profile import (through the browser extension).

	CvImportProfileEmpty = define(3019, "CV_IMPORT_PROFILE_EMPTY", http.StatusUnprocessableEntity, "The profile capture has nothing to import")

	// jobs: 4000-4999.

	ListingNotFound     = define(4001, "LISTING_NOT_FOUND", http.StatusNotFound, "No such job listing")
	ListingArchived     = define(4002, "LISTING_ARCHIVED", http.StatusConflict, "The listing is archived: restore it to change its status")
	ListingAlreadySaved = define(4003, "LISTING_ALREADY_SAVED", http.StatusConflict, "A listing with this address is already saved")
	ListingTextTooLong  = define(4004, "LISTING_TEXT_TOO_LONG", http.StatusRequestEntityTooLarge, "The listing text is longer than 60 000 characters")
	ListingTextMissing  = define(4005, "LISTING_TEXT_MISSING", http.StatusUnprocessableEntity, "The listing has no description to extract from")

	// tailoring: 5000-5999.

	TailoringNotFound           = define(5001, "TAILORING_NOT_FOUND", http.StatusNotFound, "No such tailored CV")
	TailoringNotReady           = define(5002, "TAILORING_NOT_READY", http.StatusConflict, "The tailored CV is not ready yet")
	TailoringRevisionConflict   = define(5003, "TAILORING_REVISION_CONFLICT", http.StatusConflict, "The tailored CV was changed since it was loaded")
	TailoringMainCvMissing      = define(5004, "TAILORING_MAIN_CV_MISSING", http.StatusUnprocessableEntity, "Save the main CV before tailoring it")
	TailoringNotFailed          = define(5005, "TAILORING_NOT_FAILED", http.StatusConflict, "Only a failed tailoring can be run again")
	CoverLetterNotReady         = define(5006, "COVER_LETTER_NOT_READY", http.StatusConflict, "The cover letter is not ready yet")
	CoverLetterInProgress       = define(5007, "COVER_LETTER_IN_PROGRESS", http.StatusConflict, "A cover letter is being written already")
	CoverLetterRevisionConflict = define(5008, "COVER_LETTER_REVISION_CONFLICT", http.StatusConflict, "The cover letter was changed since it was loaded")
	CoverLetterNothingTruthful  = define(5009, "COVER_LETTER_NOTHING_TRUTHFUL", http.StatusUnprocessableEntity, "The honesty check kept nothing of the cover letter")

	// tailoring, interview preparation (D-30).
	InterviewPrepNotFound         = define(5010, "INTERVIEW_PREP_NOT_FOUND", http.StatusNotFound, "No such interview preparation")
	InterviewPrepInProgress       = define(5011, "INTERVIEW_PREP_IN_PROGRESS", http.StatusConflict, "An interview preparation is being written already")
	InterviewPrepNotReady         = define(5012, "INTERVIEW_PREP_NOT_READY", http.StatusConflict, "The interview preparation is not ready yet")
	InterviewPrepQuestionNotFound = define(5013, "INTERVIEW_PREP_QUESTION_NOT_FOUND", http.StatusNotFound, "No such interview question")
	InterviewPrepNothingTruthful  = define(5014, "INTERVIEW_PREP_NOTHING_TRUTHFUL", http.StatusUnprocessableEntity, "The honesty check kept no interview question")

	// autofill: 6000-6999.

	AutofillAnswerNotFound    = define(6001, "AUTOFILL_ANSWER_NOT_FOUND", http.StatusNotFound, "No such saved answer")
	AutofillAnswerExists      = define(6002, "AUTOFILL_ANSWER_EXISTS", http.StatusConflict, "An answer to this question is saved already")
	AutofillSensitiveQuestion = define(6003, "AUTOFILL_SENSITIVE_QUESTION", http.StatusUnprocessableEntity, "Sensitive questions are never filled, so their answers are not saved")
	AutofillFileNotFound      = define(6004, "AUTOFILL_FILE_NOT_FOUND", http.StatusNotFound, "There is no CV file to attach")

	// inbox: 7000-7999.

	NotificationNotFound = define(7001, "NOTIFICATION_NOT_FOUND", http.StatusNotFound, "No such notification")

	// listings (discovery, sources, search profile): 8000-8999.

	DiscoverListingNotFound   = define(8001, "DISCOVER_LISTING_NOT_FOUND", http.StatusNotFound, "No such discovered listing")
	SourceNotFound            = define(8002, "SOURCE_NOT_FOUND", http.StatusNotFound, "No such source")
	SourceIntervalTooShort    = define(8003, "SOURCE_INTERVAL_TOO_SHORT", http.StatusBadRequest, "The interval is shorter than the source allows")
	SourceDisabled            = define(8004, "SOURCE_DISABLED", http.StatusConflict, "The source is disabled")
	DiscoverCvUnsupportedType = define(8005, "DISCOVER_CV_UNSUPPORTED_TYPE", http.StatusUnsupportedMediaType, "The CV file must be a PDF, DOCX or plain text file")
	DiscoverCvTooLarge        = define(8006, "DISCOVER_CV_TOO_LARGE", http.StatusRequestEntityTooLarge, "The CV file is larger than 5 MB")
	DiscoverCvUnreadable      = define(8007, "DISCOVER_CV_UNREADABLE", http.StatusUnprocessableEntity, "The CV file could not be read")
	DiscoverCvNoText          = define(8008, "DISCOVER_CV_NO_TEXT", http.StatusUnprocessableEntity, "The CV file has no text to read")
	DiscoverMainCvMissing     = define(8009, "DISCOVER_MAIN_CV_MISSING", http.StatusUnprocessableEntity, "Save the main CV before suggesting search terms from it")

	// alerts: 9000-9999.

	AlertAreaCityUnknown = define(9001, "ALERT_AREA_CITY_UNKNOWN", http.StatusBadRequest, "The city is not in the gazetteer for that country")
	AlertCountryUnknown  = define(9002, "ALERT_COUNTRY_UNKNOWN", http.StatusBadRequest, "The country code is not known")
	AlertTimeZoneUnknown = define(9003, "ALERT_TIME_ZONE_UNKNOWN", http.StatusBadRequest, "The time zone name is not known")
	AlertLanguageUnknown = define(9004, "ALERT_LANGUAGE_UNKNOWN", http.StatusBadRequest, "The spoken language code is not known")
)

// All returns every entry, ordered by code.
func All() []Entry {
	out := slices.Clone(catalogue)
	slices.SortFunc(out, func(a, b Entry) int { return a.Code - b.Code })
	return out
}

// ForReason finds the entry written for an httpx reason (an entry's name in lower case).
func ForReason(reason string) (Entry, bool) {
	name := strings.ToUpper(reason)
	for _, e := range catalogue {
		if e.Name == name {
			return e, true
		}
	}
	return Entry{}, false
}

// ForStatus is the generic entry of an HTTP status (1000 + status), INTERNAL when there is none.
func ForStatus(status int) Entry {
	for _, e := range catalogue {
		if e.Code == 1000+status && e.HTTP == status {
			return e
		}
	}
	return Internal
}

// RangeOf returns the range a code belongs to: the narrowest one that contains it.
func RangeOf(code int) (Range, bool) {
	var found Range
	ok := false
	for _, r := range Ranges {
		if code >= r.From && code <= r.To && (!ok || r.To-r.From < found.To-found.From) {
			found, ok = r, true
		}
	}
	return found, ok
}
