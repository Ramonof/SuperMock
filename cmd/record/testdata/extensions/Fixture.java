package fixture;

import com.github.tomakehurst.wiremock.admin.Router;
import com.github.tomakehurst.wiremock.extension.*;
import com.github.tomakehurst.wiremock.extension.requestfilter.*;
import com.github.tomakehurst.wiremock.http.*;
import com.github.tomakehurst.wiremock.global.GlobalSettings;
import com.github.tomakehurst.wiremock.matching.*;
import com.github.tomakehurst.wiremock.stubbing.ServeEvent;
import com.github.tomakehurst.wiremock.stubbing.StubMapping;
import com.github.tomakehurst.wiremock.stubbing.StubMappings;
import wiremock.com.github.jknack.handlebars.Helper;
import java.util.List;
import java.util.Map;
import java.util.concurrent.atomic.AtomicInteger;

public class Fixture implements ExtensionFactory {
    public List<Extension> create(WireMockServices services) {
        if (System.getenv("WMC_API_TOKEN") != null) throw new IllegalStateException();
        try {
            Class.forName("wiremock.com.fasterxml.jackson.databind.ObjectMapper");
            throw new IllegalStateException("unexpected access to a host dependency");
        } catch (ClassNotFoundException expected) {}
        System.out.println("fixture log outside the protocol");
        AtomicInteger served = new AtomicInteger();
        AtomicInteger sent = new AtomicInteger();
        AtomicInteger actions = new AtomicInteger();
        AtomicInteger sendTime = new AtomicInteger();
        return List.of(
            new StubLifecycleListener() {
                public String getName() { return "fixture-lifecycle"; }
                public void afterStubCreated(StubMapping mapping) {
                    if ("reject-after-create".equals(mapping.getName()))
                        throw new IllegalArgumentException("fixture rejected mapping");
                }
            },
            new MappingsLoaderExtension() {
                private int loads;
                public String getName() { return "fixture-loader"; }
                public void loadMappingsInto(StubMappings store) {
                    loads++;
                    store.addMapping(StubMapping.buildFrom("""
                        {"id":"00000000-0000-4000-8000-000000000052",
                         "request":{"method":"GET","url":"/from-loader"},
                         "response":{"body":"loaded-%d"}}
                        """.formatted(loads)));
                    store.addMapping(StubMapping.buildFrom("""
                        {"request":{"method":"GET","url":"/overlap"},
                         "response":{"body":"default"}}
                        """));
                }
            },
            new TemplateHelperProviderExtension() {
                public String getName() { return "fixture-helpers"; }
                public Map<String, Helper<?>> provideTemplateHelpers() {
                    Helper<Object> label = (value, options) -> value + ":" + options.<Object>param(0, "default");
                    return Map.of("fixture-label", label);
                }
            },
            new TemplateModelDataProviderExtension() {
                public String getName() { return "fixture-model"; }
                public Map<String, Object> provideTemplateModelData(ServeEvent event) {
                    return Map.of("fixture", Map.of("prefix", "item"));
                }
            },
            new ServeEventListener() {
                public String getName() { return "fixture-events"; }
                public void beforeResponseSent(ServeEvent event, Parameters params) { sent.incrementAndGet(); }
                public void afterComplete(ServeEvent event, Parameters params) {
                    if (event.getRequest().getUrl().equals("/paced-events"))
                        sendTime.set(event.getTiming().getResponseSendTime());
                    served.incrementAndGet();
                    if (event.getRequest().getUrl().equals("/listener-error"))
                        throw new IllegalStateException("fixture afterComplete failure");
                }
            },
            new PostServeAction() {
                public String getName() { return "fixture-action"; }
                public void doAction(ServeEvent event, com.github.tomakehurst.wiremock.core.Admin admin,
                                     Parameters params) {
                    if (event.getRequest().getUrl().equals(params.getString("expected")))
                        actions.incrementAndGet();
                }
            },
            new AdminApiExtension() {
                public String getName() { return "fixture-stats"; }
                public void contributeAdminApiRoutes(Router router) {
                    router.add(RequestMethod.GET, "/fixture-journal", (admin, event, params) -> {
                        com.github.tomakehurst.wiremock.admin.model.GetServeEventsResult history;
                        try {
                            history = services.getAdmin().getServeEvents();
                        } catch (com.github.tomakehurst.wiremock.verification.RequestJournalDisabledException disabled) {
                            // Standalone 3.13.1 can throw instead of returning a disabled result.
                            return ResponseDefinition.okForJson(Map.of("disabled", true, "rows", List.of(),
                                "stored", services.getStores().getRequestJournalStore().getAllKeys().count()));
                        }
                        var rows = history.isRequestJournalDisabled() ? List.of() :
                            history.getServeEvents().stream().map(row -> Map.of(
                                "url", row.getRequest().getUrl(),
                                "matched", row.getWasMatched(),
                                "status", row.getResponse().getStatus(),
                                "prefix", row.getResponse().getBody().length > 1024 ? "" : row.getResponse().getBodyAsBase64(),
                                "body", row.getResponse().getBody().length > 1024 ? "large" : row.getResponse().getBodyAsString())).toList();
                        return ResponseDefinition.okForJson(Map.of("disabled", history.isRequestJournalDisabled(),
                            "stored", services.getStores().getRequestJournalStore().getAllKeys().count(),
                            "count", admin.countRequestsMatching(RequestPatternBuilder.allRequests().build()).getCount(),
                            "rows", rows));
                    });
                    router.add(RequestMethod.DELETE, "/fixture-latest", (admin, event, params) -> {
                        var newest = admin.getServeEvents().getServeEvents().get(0);
                        admin.removeServeEvent(newest.getId());
                        return ResponseDefinition.okForJson(Map.of("removed", newest.getRequest().getUrl()));
                    });
                    router.add(RequestMethod.DELETE, "/fixture-journal", (admin, event, params) -> {
                        admin.resetRequests();
                        return ResponseDefinition.okForJson(Map.of("reset", true));
                    });
                    router.add(RequestMethod.GET, "/stats", (admin, event, params) ->
                        ResponseDefinition.okForJson(Map.of("served", served.get(), "sent", sent.get(),
                            "actions", actions.get(), "sendTime", sendTime.get())));
                }
            },
            new RequestMatcherExtension() {
                public String getName() { return "fixture-header"; }
                public MatchResult match(Request request, Parameters params) {
                    return MatchResult.of("yes".equals(request.getHeader("X-Fixture")));
                }
            },
            new ResponseTransformerV2() {
                public String getName() { return "fixture-transform"; }
                public boolean applyGlobally() { return false; }
                public Response transform(Response response, ServeEvent event) {
                    return Response.Builder.like(response).body("changed:" + response.getBodyAsString()).build();
                }
            }
        );
    }

    public static class FileTemplateLoader implements MappingsLoaderExtension {
        public String getName() { return "fixture-template-loader"; }
        // Some extensions cache their built mappings across reloads.
        private final StubMapping page = StubMapping.buildFrom("""
            {"request":{"method":"GET","urlPath":"/loaded-page"},
             "response":{"status":200,"bodyFileName":"docs/{{request.query.lang}}/index.txt",
             "headers":{"X-Lang":"{{request.query.lang}}"},"transformers":["response-template"]}}
            """);
        public void loadMappingsInto(StubMappings store) {
            store.addMapping(page);
            store.addMapping(StubMapping.buildFrom("""
                {"request":{"method":"GET","url":"/filtered"},
                 "response":{"status":200,"bodyFileName":"media/{{request.headers.X-Product}}.bin",
                 "transformers":["response-template"],"transformerParameters":{"disableBodyFileTemplating":true}}}
                """));
        }
    }

    public static class FileLoader implements MappingsLoaderExtension {
        public String getName() { return "fixture-file-loader"; }
        public void loadMappingsInto(StubMappings store) {
            store.addMapping(StubMapping.buildFrom("""
                {"request":{"method":"GET","urlPath":"/loaded-text"},
                 "response":{"status":200,"bodyFileName":"loader/greet.txt","transformers":["response-template"]}}
                """));
            store.addMapping(StubMapping.buildFrom("""
                {"request":{"method":"GET","urlPath":"/loaded-bytes"},
                 "response":{"status":200,"bodyFileName":"loader/data.bin","transformers":["fixture-file"]}}
                """));
        }
    }

    public static class FileIdentity implements ResponseDefinitionTransformerV2 {
        public String getName() { return "fixture-file"; }
        public boolean applyGlobally() { return false; }
        public ResponseDefinition transform(ServeEvent event) {
            var response = event.getResponseDefinition();
            if (!response.specifiesBodyFile()) {
                return new com.github.tomakehurst.wiremock.client.ResponseDefinitionBuilder()
                    .withStatus(409).withBody("missing file reference").build();
            }
            return com.github.tomakehurst.wiremock.client.ResponseDefinitionBuilder.like(response)
                .withHeader("X-File-Name", response.getBodyFileName()).build();
        }
    }

    public static class TransformProxy implements ResponseDefinitionTransformerV2 {
        public String getName() { return "fixture-forward"; }
        public boolean applyGlobally() { return false; }
        public ResponseDefinition transform(ServeEvent event) {
            return new com.github.tomakehurst.wiremock.client.ResponseDefinitionBuilder()
                .proxiedFrom(event.getRequest().getHeader("X-Fixture-Upstream")).build();
        }
    }

    public static class ProxyLoader implements MappingsLoaderExtension {
        private int loads;
        public String getName() { return "fixture-proxy-loader"; }
        public void loadMappingsInto(StubMappings store) {
            String target = ++loads == 2 ? "http://unapproved.invalid" : "http://{{request.query.peer}}";
            store.addMapping(StubMapping.buildFrom("""
                {"request":{"method":"GET","urlPath":"/loaded-proxy"},
                 "response":{"proxyBaseUrl":"%s/v%d","transformers":["response-template"]}}
                """.formatted(target, loads)));
        }
    }

    public static class DataLoader implements MappingsLoaderExtension {
        private int loads;
        public String getName() { return "fixture-data-loader"; }
        public void loadMappingsInto(StubMappings store) {
            String query = switch (++loads) {
                case 1 -> "sku = '{{request.body}}' AND qty > 2";
                case 2 -> "qty >";
                default -> "sku = '{{request.body}}' AND qty <= 2";
            };
            store.addMapping(StubMapping.buildFrom("""
                {"name":"loaded CSV","request":{"method":"POST","url":"/loaded-data",
                 "customMatcher":{"name":"data-exists","parameters":{"id":"cloudStock","query":"%s"}}},
                 "response":{"body":"{{data.items.0.sku}}-{{data.items.0.qty}}","transformers":["response-template"]}}
                """.formatted(query)));
        }
    }

    // Publish only this extension's setting, not WireMock's global admin API.
    public static class Settings implements AdminApiExtension, GlobalSettingsListener, StubRequestFilterV2 {
        private volatile String mode = "default";
        private String before = "";
        private String after = "";
        public String getName() { return "fixture-settings"; }
        public void contributeAdminApiRoutes(Router router) {
            router.add(RequestMethod.PUT, "/fixture-mode", (admin, event, params) -> {
                String value = event.getRequest().getBodyAsString();
                if (!List.of("red", "blue").contains(value)) return ResponseDefinition.notFound();
                var current = admin.getGlobalSettings().getSettings();
                admin.updateGlobalSettings(current.copy().extended(Parameters.one("mode", value)).build());
                return ResponseDefinition.okForJson(Map.of("before", before, "after", after));
            });
        }
        public void beforeGlobalSettingsUpdated(GlobalSettings old, GlobalSettings next) {
            before = mode;
            after = "";
        }
        public void afterGlobalSettingsUpdated(GlobalSettings old, GlobalSettings next) {
            mode = next.getExtended().getString("mode");
            after = mode;
        }
        public RequestFilterAction filter(Request req, ServeEvent event) {
            return RequestFilterAction.continueWith(RequestWrapper.create()
                .addHeader("X-Mode", mode).wrap(req));
        }
    }

    public static class AdminFilter implements AdminRequestFilterV2 {
        public String getName() { return "fixture-admin-filter"; }
        public RequestFilterAction filter(Request req, ServeEvent event) {
            if ("stop".equals(req.getHeader("X-Fixture-Mode")))
                return RequestFilterAction.stopWith(ResponseDefinition.noContent());
            return RequestFilterAction.continueWith(RequestWrapper.create()
                .addHeader("X-Admin-Filtered", "yes").wrap(req));
        }
    }

    public static class AdminEcho implements AdminApiExtension {
        public String getName() { return "fixture-admin-echo"; }
        public void contributeAdminApiRoutes(Router router) {
            router.add(RequestMethod.GET, "/echo", (admin, event, params) ->
                ResponseDefinition.okForJson(Map.of("filtered",
                    "yes".equals(event.getRequest().getHeader("X-Admin-Filtered")))));
        }
    }

    public static class Filter implements StubRequestFilterV2 {
        public String getName() { return "fixture-filter"; }
        public RequestFilterAction filter(Request req, ServeEvent event) {
            if (req.getUrl().equals("/upload") && req.isMultipart() && req.getPart("file") != null)
                return RequestFilterAction.continueWith(RequestWrapper.create()
                    .addHeader("X-Uploaded-File", req.getPart("file").getFileName()).wrap(req));
            if (req.getUrl().equals("/filtered"))
                return RequestFilterAction.continueWith(RequestWrapper.create()
                    .addHeader("X-Product", "box").addCookie("quantity", Cookie.cookie("12")).wrap(req));
            return req.getUrl().equals("/stop")
                ? RequestFilterAction.stopWith(ResponseDefinition.noContent())
                : RequestFilterAction.continueWith(req);
        }
    }
}
