package newsletter

import (
	"net/http"

	"github.com/danielgtaylor/huma/v2"
)

func (p *Plugin) registerAdminRoutes(api huma.API) {
	huma.Register(api, huma.Operation{
		OperationID: "newsletter-list-lists",
		Method:      http.MethodGet,
		Path:        "/api/newsletter/lists",
		Summary:     "List newsletter lists",
		Tags:        []string{"Newsletter"},
	}, p.listLists)

	huma.Register(api, huma.Operation{
		OperationID:   "newsletter-create-list",
		Method:        http.MethodPost,
		Path:          "/api/newsletter/lists",
		Summary:       "Create newsletter list",
		Tags:          []string{"Newsletter"},
		DefaultStatus: http.StatusCreated,
	}, p.createList)

	huma.Register(api, huma.Operation{
		OperationID: "newsletter-update-list",
		Method:      http.MethodPut,
		Path:        "/api/newsletter/lists/{id}",
		Summary:     "Update newsletter list",
		Tags:        []string{"Newsletter"},
	}, p.updateList)

	huma.Register(api, huma.Operation{
		OperationID: "newsletter-delete-list",
		Method:      http.MethodDelete,
		Path:        "/api/newsletter/lists/{id}",
		Summary:     "Delete newsletter list",
		Tags:        []string{"Newsletter"},
	}, p.deleteList)

	huma.Register(api, huma.Operation{
		OperationID: "newsletter-list-subscribers",
		Method:      http.MethodGet,
		Path:        "/api/newsletter/lists/{id}/subscribers",
		Summary:     "List newsletter subscribers",
		Tags:        []string{"Newsletter"},
	}, p.listSubscribers)

	huma.Register(api, huma.Operation{
		OperationID: "newsletter-import-subscribers",
		Method:      http.MethodPost,
		Path:        "/api/newsletter/lists/{id}/subscribers/import",
		Summary:     "Bulk import newsletter subscribers",
		Tags:        []string{"Newsletter"},
	}, p.importSubscribers)

	huma.Register(api, huma.Operation{
		OperationID: "newsletter-delete-subscriber",
		Method:      http.MethodDelete,
		Path:        "/api/newsletter/lists/{id}/subscribers/{subId}",
		Summary:     "Delete newsletter subscriber",
		Tags:        []string{"Newsletter"},
	}, p.deleteSubscriber)

	huma.Register(api, huma.Operation{
		OperationID: "newsletter-list-issues",
		Method:      http.MethodGet,
		Path:        "/api/newsletter/lists/{id}/issues",
		Summary:     "List newsletter issues",
		Tags:        []string{"Newsletter"},
	}, p.listIssues)

	huma.Register(api, huma.Operation{
		OperationID:   "newsletter-create-issue",
		Method:        http.MethodPost,
		Path:          "/api/newsletter/lists/{id}/issues",
		Summary:       "Create newsletter draft issue",
		Tags:          []string{"Newsletter"},
		DefaultStatus: http.StatusCreated,
	}, p.createIssue)

	huma.Register(api, huma.Operation{
		OperationID: "newsletter-update-issue",
		Method:      http.MethodPut,
		Path:        "/api/newsletter/issues/{id}",
		Summary:     "Update newsletter draft issue",
		Tags:        []string{"Newsletter"},
	}, p.updateIssue)

	huma.Register(api, huma.Operation{
		OperationID: "newsletter-delete-issue",
		Method:      http.MethodDelete,
		Path:        "/api/newsletter/issues/{id}",
		Summary:     "Delete newsletter draft issue",
		Tags:        []string{"Newsletter"},
	}, p.deleteIssue)

	huma.Register(api, huma.Operation{
		OperationID: "newsletter-test-issue",
		Method:      http.MethodPost,
		Path:        "/api/newsletter/issues/{id}/test",
		Summary:     "Send test email for newsletter issue",
		Tags:        []string{"Newsletter"},
	}, p.testIssue)

	huma.Register(api, huma.Operation{
		OperationID: "newsletter-send-issue",
		Method:      http.MethodPost,
		Path:        "/api/newsletter/issues/{id}/send",
		Summary:     "Send newsletter issue to all subscribed members",
		Tags:        []string{"Newsletter"},
	}, p.sendIssue)

	huma.Register(api, huma.Operation{
		OperationID: "newsletter-list-deliveries",
		Method:      http.MethodGet,
		Path:        "/api/newsletter/issues/{id}/deliveries",
		Summary:     "List delivery records for a newsletter issue",
		Tags:        []string{"Newsletter"},
	}, p.listDeliveries)
}
