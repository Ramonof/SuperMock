import com.github.tomakehurst.wiremock.admin.*;
import com.github.tomakehurst.wiremock.admin.tasks.NotFoundAdminTask;
import com.github.tomakehurst.wiremock.client.ResponseDefinitionBuilder;
import com.github.tomakehurst.wiremock.common.Json;
import com.github.tomakehurst.wiremock.core.*;
import com.github.tomakehurst.wiremock.extension.*;
import com.github.tomakehurst.wiremock.extension.requestfilter.*;
import com.github.tomakehurst.wiremock.http.*;
import com.github.tomakehurst.wiremock.http.multipart.PartParser;
import com.github.tomakehurst.wiremock.matching.MatchResult;
import com.github.tomakehurst.wiremock.matching.RequestMatcherExtension;
import com.github.tomakehurst.wiremock.stubbing.Scenario;
import com.github.tomakehurst.wiremock.stubbing.ServeEvent;
import com.github.tomakehurst.wiremock.stubbing.StubMapping;
import com.github.tomakehurst.wiremock.verification.LoggedRequest;
import java.io.*;
import java.net.URL;
import java.net.URLDecoder;
import java.net.URLClassLoader;
import java.nio.charset.StandardCharsets;
import java.nio.file.Path;
import java.util.*;
import java.util.jar.JarFile;

// A private stdio worker. WireMockApp supplies the extension lifecycle and
// request pipeline, but no Jetty listener or built-in management API.
class ExtensionHost implements Container {
    // Use the platform and the supplied WireMock API, never the host's
    // application dependencies. Other libraries must accompany the extension.
    private static class PluginLoader extends URLClassLoader {
        PluginLoader(URL[] jars) { super(jars, ClassLoader.getPlatformClassLoader()); }

        @Override protected Class<?> loadClass(String name, boolean resolve) throws ClassNotFoundException {
            // Standalone relocates the Handlebars types exposed by
            // TemplateHelperProviderExtension. Both sides need the same class.
            if (name.startsWith("com.github.tomakehurst.wiremock.")
                    || name.startsWith("wiremock.com.github.jknack.handlebars.")) {
                try {
                    return Extension.class.getClassLoader().loadClass(name);
                } catch (ClassNotFoundException absent) {
                    // A plugin may also declare its own classes in this namespace.
                }
            }
            return super.loadClass(name, resolve);
        }
    }

    // One worker handles one request at a time. Keep matches by rule, since
    // scenario selection can discard an otherwise matching candidate.
    private static class CSV extends RequestMatcherExtension implements TemplateModelDataProviderExtension {
        private final BufferedReader in;
        private final PrintStream out;
        private final Map<Parameters,Integer> indices = new IdentityHashMap<>();
        private final Map<Parameters,String> matches = new IdentityHashMap<>();
        private int remaining;
        private Thread owner;

        CSV(BufferedReader in, PrintStream out) { this.in = in; this.out = out; }
        public String getName() { return "data-exists"; }

        void register(StubMapping[] mappings, List<StubMapping> defaults) {
            var next = new IdentityHashMap<Parameters,Integer>();
            var inputs = new ArrayList<Map<String,Object>>();
            // YAML indices are non-negative. Loader predicates have their
            // own namespace, independent of WireMock's sorted mapping order.
            for (var mapping : defaults) {
                var matcher = mapping.getRequest().getCustomMatcher();
                var response = mapping.getResponse();
                boolean data = matcher != null && getName().equals(matcher.getName());
                if (!data && !response.isProxyResponse()) continue;
                if (data) next.put(matcher.getParameters(), -1 - inputs.size());
                var proxy = new HashMap<String,Object>();
                if (response.isProxyResponse()) {
                    if (response.getProxyBaseUrl() == null)
                        throw new IllegalArgumentException("expected a proxy origin");
                    proxy.put("proxyBaseUrl", response.getProxyBaseUrl());
                    proxy.put("transformers", response.getTransformers());
                }
                inputs.add(Map.of("name", Objects.toString(mapping.getName(), ""),
                    "request", data ? Map.of("customMatcher", matcher) : Map.of(), "response", proxy));
            }
            if (!inputs.isEmpty()) {
                String message = Json.write(inputs).replace("\n", "").replace("\r", "");
                if (message.getBytes(StandardCharsets.UTF_8).length > (20 << 20))
                    throw new IllegalArgumentException("loader inputs too large");
                out.println("+" + message);
                try {
                    if (!"ok".equals(in.readLine()))
                        throw new IllegalArgumentException("invalid loader inputs");
                } catch (IOException ex) { throw new UncheckedIOException(ex); }
            }
            for (int i = 0; i < mappings.length; i++) {
                var matcher = mappings[i].getRequest().getCustomMatcher();
                if (matcher != null && getName().equals(matcher.getName()))
                    next.put(matcher.getParameters(), i);
            }
            indices.clear();
            indices.putAll(next);
        }

        void begin() { owner = Thread.currentThread(); remaining = 16 << 20; }
        void end() { owner = null; matches.clear(); }

        public MatchResult match(Request req, Parameters params) {
            if (owner != Thread.currentThread()) return MatchResult.noMatch();
            Integer index = indices.get(params);
            if (index == null) return MatchResult.noMatch();
            if (!matches.containsKey(params)) {
                var headers = new LinkedHashMap<String,List<String>>();
                for (var h : req.getHeaders().all()) headers.put(h.key(), h.values());
                var lookup = new HashMap<String,Object>();
                lookup.put("index", index);
                lookup.put("method", req.getMethod().getName());
                lookup.put("url", req.getUrl());
                lookup.put("scheme", req.getScheme());
                lookup.put("headers", headers);
                lookup.put("params", req.getPathParameters());
                var cookies = new LinkedHashMap<String,List<String>>();
                req.getCookies().forEach((name, cookie) -> cookies.put(name, cookie.values()));
                lookup.put("cookies", cookies);
                // One byte past the native JSONPath limit lets Go detect truncation.
                byte[] body = req.getBody();
                if (body != null && body.length > 0)
                    lookup.put("body", body.length > (1 << 20) ? Arrays.copyOf(body, (1 << 20) + 1) : body);
                out.println("?" + Json.write(lookup).replace("\n", "").replace("\r", ""));
                try {
                    String rows = in.readLine();
                    // An empty line means no match. [] is a successful optional selection.
                    if (rows == null || (!rows.isEmpty() && !rows.startsWith("[")) || (remaining -= rows.length()) < 0)
                        throw new IllegalStateException();
                    matches.put(params, rows);
                } catch (IOException ex) { throw new UncheckedIOException(ex); }
            }
            return MatchResult.of(!matches.get(params).isEmpty());
        }

        private static class Rows extends ArrayList<Object> {
            private final String json;
            Rows(String json) { super((List<?>) Json.read(json, List.class)); this.json = json; }
            @Override public String toString() { return json; }
        }

        public Map<String,Object> provideTemplateModelData(ServeEvent event) {
            if (owner != Thread.currentThread() || event.getStubMapping() == null) return Map.of();
            var matcher = event.getStubMapping().getRequest().getCustomMatcher();
            String rows = matcher == null ? null : matches.get(matcher.getParameters());
            return rows == null || rows.isEmpty() ? Map.of() : Map.of("data", Map.of("items", new Rows(rows)));
        }
    }

    // WireMock assembles the final URI, headers and body after filters and
    // response templating. Go checks this exact destination and does the I/O.
    public static class Upstream {
        public int status;
        public Map<String,List<String>> headers;
        public byte[] body;
    }

    private static class ProxyClient implements com.github.tomakehurst.wiremock.http.client.HttpClient,
            ResponseDefinitionTransformerV2 {
        private boolean rewrite;
        public String getName() { return "supermock-proxy"; }
        public ResponseDefinition transform(ServeEvent event) {
            var stub = event.getStubMapping();
            rewrite = stub != null && stub.getMetadata() != null
                && Boolean.TRUE.equals(stub.getMetadata().get("supermockRewriteOriginHostname"));
            return event.getResponseDefinition();
        }

        private final BufferedReader in;
        private final PrintStream out;
        private Thread owner;

        ProxyClient(BufferedReader in, PrintStream out) { this.in = in; this.out = out; }

        public Response execute(Request request) throws IOException {
            if (owner != Thread.currentThread()) return Response.response().status(403).build();
            var headers = new LinkedHashMap<String,List<String>>();
            for (var h : request.getHeaders().all()) headers.put(h.key(), h.values());
            var q = new HashMap<String,Object>();
            q.put("url", request.getAbsoluteUrl());
            q.put("rewriteOriginHostname", rewrite);
            q.put("method", request.getMethod().getName());
            q.put("headers", headers);
            q.put("body", request.getBody());
            out.println(">" + Json.write(q).replace("\n", "").replace("\r", ""));
            var reply = Json.read(in.readLine(), Upstream.class);
            var fields = new ArrayList<HttpHeader>();
            reply.headers.forEach((k, v) -> fields.add(new HttpHeader(k, v)));
            return Response.response().status(reply.status).headers(new HttpHeaders(fields)).body(reply.body).build();
        }
    }

    private final boolean proxyEnabled = Boolean.getBoolean("supermock.runner.proxy");
    private final ProxyClient proxy;
    private final CSV csv;
    private final WireMockApp app;
    private final RequestHandler stubs;
    private final RequestHandler admin;
    private int port;

    public int port() { return port; }
    public void shutdown() { throw new UnsupportedOperationException(); }

    private ExtensionHost(ClassLoader loader, BufferedReader in, PrintStream out) {
        csv = new CSV(in, out);
        proxy = new ProxyClient(in, out);
        var config = WireMockConfiguration.options().usingFilesUnderDirectory("files")
            .extensionScanningEnabled(false).stubRequestLoggingDisabled(true)
            .disableRequestJournal().withPermittedSystemKeys("(?!)");
        // A transformer can turn a static response into a proxy after mapping validation.
        config.httpClientFactory((options, trust, hosts, reverse) -> proxy);
        int count = 0;
        for (var extension : ServiceLoader.load(Extension.class, loader)) {
            config.extensions(extension);
            count++;
        }
        for (var factory : ServiceLoader.load(ExtensionFactory.class, loader)) {
            if (!factory.isLoadable()) continue;
            config.extensionFactories(factory);
            count++;
        }
        if (count == 0) throw new IllegalArgumentException("no extensions");
        config.extensions(csv);
        if (proxyEnabled) config.extensions(proxy);
        app = new WireMockApp(config, this);
        if (app.getExtensions().ofType(RequestMatcherExtension.class).get(csv.getName()) != csv)
            throw new IllegalArgumentException("reserved matcher name");
        if (proxyEnabled && !app.getExtensions().ofType(com.github.tomakehurst.wiremock.http.client.HttpClientFactory.class).isEmpty())
            throw new IllegalArgumentException("Runner manages the proxy HTTP client");
        stubs = app.buildStubRequestHandler();
        var extensions = app.getExtensions();
        var defaults = AdminRoutes.forClient();
        var routes = new AdminRoutes(extensions.ofType(AdminApiExtension.class).values(), config.getStores()) {
            @Override public AdminTask taskFor(RequestMethod method, String path) {
                if (!(defaults.taskFor(method, path) instanceof NotFoundAdminTask))
                    return new NotFoundAdminTask();
                return super.taskFor(method, path);
            }
        };
        admin = new AdminRequestHandler(routes, app, new BasicResponseRenderer(),
            config.getAdminAuthenticator(), false,
            extensions.ofType(RequestFilter.class).values().stream().filter(RequestFilter::applyToAdmin).toList(),
            extensions.ofType(RequestFilterV2.class).values().stream().filter(RequestFilterV2::applyToAdmin).toList(),
            config.getDataTruncationSettings());
    }

    private boolean loaded;

    private void prepare(StubMapping mapping) {
        var response = mapping.getResponse();
        if (response != null && response.getChunkedDribbleDelay() != null) {
            var chunks = response.getChunkedDribbleDelay();
            if (chunks.getNumberOfChunks() < 1 || chunks.getNumberOfChunks() > 10000
                    || chunks.getTotalDuration() < 1 || chunks.getTotalDuration() > 60000)
                throw new IllegalArgumentException();
        }
        if (mapping.getRequest() == null || response == null || response.specifiesBodyFile())
            throw new IllegalArgumentException();
        if (response.isProxyResponse()) {
            var meta = mapping.getMetadata();
            if (meta != null && meta.containsKey("supermockRewriteOriginHostname")
                    && !(meta.get("supermockRewriteOriginHostname") instanceof Boolean))
                throw new IllegalArgumentException();
            if (!proxyEnabled || response.specifiesBodyContent() || response.getFault() != null)
                throw new IllegalArgumentException();
            // Standalone appends added headers. Cloud replaces existing
            // values, so remove the original fields before adding them.
            var builder = new ResponseDefinitionBuilder.ProxyResponseDefinitionBuilder(
                ResponseDefinitionBuilder.like(response));
            if (response.getRemoveProxyRequestHeaders() != null)
                response.getRemoveProxyRequestHeaders().forEach(builder::withRemoveRequestHeader);
            if (response.getAdditionalProxyRequestHeaders() != null) {
                for (var h : response.getAdditionalProxyRequestHeaders().all()) {
                    builder.withRemoveRequestHeader(h.key());
                    builder.withAdditionalRequestHeader(h.key(), h.firstValue());
                }
            }
            mapping.setResponse(builder.build());
        }
    }

    private void reload(String json) {
        var mappings = Json.read(json, StubMapping[].class);
        for (var mapping : mappings) prepare(mapping);

        // WireMockApp already ran MappingsLoaderExtension on startup. On a
        // changed bundle refresh these defaults before installing local rules.
        // Keep Java objects (including custom matchers) in insertion order for
        // rollback, without calling a potentially stateful loader a second time.
        var scenarios = app.getAllScenarios().getScenarios();
        var previous = app.listAllStubMappings().getMappings().stream()
            .sorted(Comparator.comparingLong(StubMapping::getInsertionIndex)).toList();
        try {
            if (loaded) app.resetToDefaultMappings();
            var defaults = app.listAllStubMappings().getMappings();
            for (var mapping : defaults) prepare(mapping);
            // Avoid persisting YAML mappings to the worker's default file
            // source, which would load stale copies during the next reset.
            app.loadMappingsUsing(store -> {
                for (var mapping : mappings) {
                    if (mapping.getId() == null) mapping.setId(UUID.randomUUID());
                    store.addMapping(mapping);
                }
            });
            app.resetScenarios();
            csv.register(mappings, defaults);
            loaded = true;
        } catch (RuntimeException failure) {
            if (loaded) {
                app.resetMappings();
                app.loadMappingsUsing(store -> previous.forEach(store::addMapping));
                // Adding the old mappings reconstructs every scenario at
                // Started, even when a listener failed after a partial install.
                for (var scenario : scenarios) {
                    if (!Scenario.STARTED.equals(scenario.getState()))
                        app.setScenarioState(scenario.getId(), scenario.getState());
                }
            }
            throw failure;
        }
    }

    // LoggedRequest's JSON constructor does not populate formParameters.
    // Match the servlet adapter's body-only view before invoking any filters.
    private static Request withForm(LoggedRequest request) {
        var type = request.contentTypeHeader();
        String mime = Objects.toString(type.mimeTypePart(), "").trim().toLowerCase(Locale.ROOT);
        if (mime.startsWith("multipart/")) {
            Collection<Request.Part> parts;
            try {
                parts = PartParser.parseFrom(request);
            } catch (Exception malformed) {
                throw new IllegalArgumentException("invalid multipart body", malformed);
            }
            return new RequestWrapper(request) {
                @Override public boolean isMultipart() { return true; }
                @Override public Collection<Part> getParts() { return parts; }
                @Override public Part getPart(String name) {
                    return parts.stream().filter(p -> Objects.equals(name, p.getName()))
                        .findFirst().orElse(null);
                }
            };
        }
        if (!mime.equals("application/x-www-form-urlencoded")) return request;
        var charset = type.charset();
        var raw = request.getBodyAsString();
        var fields = new LinkedHashMap<String,List<String>>();
        int count = 0;
        for (int from = 0; from < raw.length();) {
            int end = raw.indexOf('&', from);
            if (end < 0) end = raw.length();
            if (end > from) {
                if (++count > 10000) throw new IllegalArgumentException("too many form fields");
                var pair = raw.substring(from, end);
                int eq = pair.indexOf('=');
                var name = URLDecoder.decode(eq < 0 ? pair : pair.substring(0, eq), charset);
                var value = eq < 0 ? "" : URLDecoder.decode(pair.substring(eq + 1), charset);
                fields.computeIfAbsent(name, k -> new ArrayList<>()).add(value);
            }
            from = end + 1;
        }
        var params = new LinkedHashMap<String,FormParameter>();
        fields.forEach((key, values) -> params.put(key, new FormParameter(key, values)));
        return new RequestWrapper(request) {
            @Override public FormParameter formParameter(String key) {
                return params.getOrDefault(key, FormParameter.absent(key));
            }
            @Override public Map<String,FormParameter> formParameters() { return params; }
        };
    }

    private Map<String,Object> handle(String json, boolean isAdmin) {
        Request request;
        try {
            request = withForm(Json.read(json, LoggedRequest.class));
        } catch (IllegalArgumentException malformed) {
            return Map.of("status", 400);
        }
        port = request.getPort();
        var output = new HashMap<String,Object>();
        (isAdmin ? admin : stubs).handle(request, (req, res, attrs) -> {
            var headers = new LinkedHashMap<String,List<String>>();
            if (res.getHeaders() != null) {
                for (var header : res.getHeaders().all()) headers.put(header.key(), header.values());
            }
            output.put("headers", headers);
            output.put("body", res.getBody());
            output.put("status", res.getStatus());
            output.put("delay", res.getInitialDelay());
            output.put("chunks", res.getChunkedDribbleDelay());
            if (res.getFault() != null) output.put("fault", res.getFault().name());
        }, null);
        return output;
    }

    private void run(BufferedReader in, PrintStream out) throws IOException {
        try {
            for (String line; (line = in.readLine()) != null;) {
                try {
                    String message = line.substring(1);
                    if (line.charAt(0) == 'R') {
                        csv.begin();
                        if (proxyEnabled) proxy.owner = Thread.currentThread();
                    }
                    switch (line.charAt(0)) {
                        case 'L' -> { reload(message); out.println("{\"status\":200}"); }
                        case 'A', 'R' -> out.println(Json.write(handle(message, line.charAt(0) == 'A'))
                            .replace("\n", "").replace("\r", ""));
                        default -> throw new IllegalArgumentException();
                    }
                } catch (Exception ex) {
                    // Exception messages can include credentials or request data.
                    out.println("{\"error\":\"" + ex.getClass().getSimpleName() + "\"}");
                } finally {
                    proxy.rewrite = false;
                    proxy.owner = null;
                    csv.end();
                }
            }
        } finally {
            app.getExtensions().stopAll();
            app.getOptions().getStores().stop();
        }
    }

    public static void main(String[] args) throws Exception {
        var out = new PrintStream(System.out, true, StandardCharsets.UTF_8);
        var in = new BufferedReader(new InputStreamReader(System.in, StandardCharsets.UTF_8));
        // Extension output must not be able to mix with protocol replies.
        System.setOut(System.err);
        System.setIn(InputStream.nullInputStream());
        var jars = new URL[args.length];
        for (int i = 0; i < args.length; i++) {
            try (var jar = new JarFile(args[i])) {
                var manifest = jar.getManifest();
                if (manifest != null && manifest.getMainAttributes().getValue("Class-Path") != null)
                    throw new IllegalArgumentException("supply dependencies directly in extensions/");
            }
            jars[i] = Path.of(args[i]).toUri().toURL();
        }
        try (var loader = new PluginLoader(jars)) {
            Thread.currentThread().setContextClassLoader(loader);
            new ExtensionHost(loader, in, out).run(in, out);
        }
    }
}
