package app

import (
	"SuperStub/internal/domain/models"
	"SuperStub/internal/storage/postgresql"
	"SuperStub/internal/utils"
	"context"
	"strconv"
	"strings"
	"testing"
	"time"
)

func checkOIDCPortal(t *testing.T, root *postgresql.Storage, call mappingCall, admin string, member models.User, project int) {
	t.Helper()
	ctx := context.Background()
	id := strconv.Itoa(project)
	path := "/api/v1/mock-apis/" + id + "/settings/openapi"
	local := "/api/v1/projects/" + id + "/openapi-contract"
	portal := "/api/v1/public/openapi/" + id
	const document = `{"openapi":"3.0.3","info":{"title":"Members Only","version":"1"},"paths":{}}`
	call("PUT", local, admin, document, 204)
	defer call("DELETE", local, admin, "", 204)
	const protected = `{"openapi":{"portalEnabled":true,"portalSecurity":{"type":"OIDC"},"validationMode":"soft"}}`
	call("PUT", local+"?publicDocumentation=true&portalSecurity=%zz", admin, document, 400)
	call("GET", portal, "", "", 404)
	call("PUT", path, admin, protected, 200)
	call("PUT", path, admin, `{"openapi":{"portalEnabled":true,"validationMode":"soft"}}`, 200)
	call("PUT", local+"?mode=soft", admin, document, 204)
	if got := call("GET", path, admin, "", 200); !strings.Contains(got, `"portalSecurity":{"type":"OIDC"}`) {
		t.Fatal(got)
	}
	if got := call("GET", local+"?view=editor", admin, "", 200); !strings.Contains(got, `"portalSecurity":"OIDC"`) {
		t.Fatal(got)
	}
	call("PUT", local+"?portalSecurity=NONE&portalSecurity=OIDC", admin, document, 400)
	call("OPTIONS", portal, "", "", 204)
	for _, method := range []string{"GET", "HEAD"} {
		if got := call(method, portal, "", "", 401); strings.Contains(got, "Members Only") {
			t.Fatal("anonymous response disclosed contract")
		}
		call(method, portal, admin, "", 403)
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	link, err := root.LinkOIDC(ctx, member.ID, "https://id.example", "portal-reader")
	must(err)
	session, err := utils.OIDCSession(member, link.ID, time.Now().Add(time.Hour))
	must(err)
	token := session.AccessToken
	if got := call("GET", portal, token, "", 200); !strings.Contains(got, "Members Only") {
		t.Fatal(got)
	}
	if got := call("HEAD", portal, token, "", 200); got != "" {
		t.Fatal(got)
	}
	apiKey, digest, err := utils.NewAPIToken()
	must(err)
	_, err = root.RotateAPIToken(ctx, member.ID, link.ID, 0, digest)
	must(err)
	call("GET", portal, apiKey, "", 403)
	must(root.SetProjectRole(ctx, project, "user", member.ID, ""))
	call("GET", portal, token, "", 403)
	must(root.SetProjectRole(ctx, project, "user", member.ID, "read"))
	call("GET", portal, token, "", 200)
	must(root.UnlinkOIDC(ctx, member.ID, link.ID))
	call("GET", portal, token, "", 401)
	call("PUT", local+"?portalSecurity=NONE", admin, document, 204)
	call("GET", portal, "", "", 200)
	call("PUT", local+"?portalSecurity=OIDC", admin, document, 204)
	call("GET", portal, "", "", 401)
	call("PUT", local+"?publicDocumentation=false", admin, document, 204)
	call("GET", portal, "", "", 404)
}
