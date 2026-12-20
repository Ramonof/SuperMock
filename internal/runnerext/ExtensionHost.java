import com.github.tomakehurst.wiremock.admin.*;
import com.github.tomakehurst.wiremock.admin.tasks.NotFoundAdminTask;
import com.github.tomakehurst.wiremock.client.ResponseDefinitionBuilder;
import com.github.tomakehurst.wiremock.common.Json;
import com.github.tomakehurst.wiremock.common.FileSource;
import com.github.tomakehurst.wiremock.common.SingleRootFileSource;
import com.github.tomakehurst.wiremock.common.InputStreamSource;
import com.github.tomakehurst.wiremock.store.files.BlobStoreFileSource;
import com.github.tomakehurst.wiremock.core.*;
import com.github.tomakehurst.wiremock.extension.*;
import com.github.tomakehurst.wiremock.extension.requestfilter.*;
import com.github.tomakehurst.wiremock.http.*;
import com.github.tomakehurst.wiremock.http.multipart.PartParser;
import com.github.tomakehurst.wiremock.matching.MatchResult;
import com.github.tomakehurst.wiremock.matching.RequestMatcherExtension;
import com.github.tomakehurst.wiremock.store.*;
import com.github.tomakehurst.wiremock.stubbing.InMemoryScenarios;
import com.github.tomakehurst.wiremock.stubbing.SubEvent;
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

    private static Map<String,Object> requestSnapshot(Request req) {
        var headers = new LinkedHashMap<String,List<String>>();
        for (var h : req.getHeaders().all()) headers.put(h.key(), h.values());
        var lookup = new HashMap<String,Object>();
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
        return lookup;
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
                var lookup = requestSnapshot(req);
                lookup.put("index", index);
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

    private static final String REWRITE_PROXY = "proxied-hostname-rewrite";

    private static class ProxyClient implements com.github.tomakehurst.wiremock.http.client.HttpClient,
            ResponseDefinitionTransformerV2 {
        private boolean rewrite;
        public String getName() { return "supermock-proxy"; }
        public ResponseDefinition transform(ServeEvent event) {
            var stub = event.getStubMapping();
            var transformers = event.getResponseDefinition().getTransformers();
            rewrite = (transformers != null && transformers.contains(REWRITE_PROXY))
                || (stub != null && stub.getMetadata() != null
                    && Boolean.TRUE.equals(stub.getMetadata().get("supermockRewriteOriginHostname")));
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
    private static class RateRejected extends RuntimeException {
        final int retry;
        RateRejected(int retry) { this.retry = retry; }
    }

    // WireMock changes the scenario before afterMatch. Admit only the first
    // eligible candidate while the application is still selecting the rule.
    private static class Limits extends InMemoryStubMappingStore {
        private final InMemoryScenarios scenarios;
        private final BufferedReader in;
        private final PrintStream out;
        private boolean active;
        private Thread owner;

        Limits(ScenariosStore store, BufferedReader in, PrintStream out) {
            scenarios = new InMemoryScenarios(store);
            this.in = in;
            this.out = out;
        }

        private static String name(StubMapping mapping) {
            var response = mapping.getResponse();
            var transformers = response.getTransformers();
            int count = transformers == null ? 0 : Collections.frequency(transformers, "rate-limit");
            var params = response.getTransformerParameters();
            if (count == 0 && (params == null || !params.containsKey("rateLimitName"))) return "";
            if (count != 1 || params == null || !(params.get("rateLimitName") instanceof String value)
                    || value.isBlank()) throw new IllegalArgumentException("invalid rate-limit");
            return value;
        }

        boolean validate(StubMapping[] mappings, List<StubMapping> defaults) {
            var names = new TreeSet<String>();
            for (var mapping : mappings) names.add(name(mapping));
            for (var mapping : defaults) names.add(name(mapping));
            names.remove("");
            out.println("#" + Json.write(names).replace("\n", "").replace("\r", ""));
            try {
                return switch (in.readLine()) {
                    case "off" -> false;
                    case "enabled" -> true;
                    default -> throw new IllegalArgumentException("invalid rate limits");
                };
            } catch (IOException ex) { throw new UncheckedIOException(ex); }
        }

        private void admit(StubMapping mapping) {
            out.println("!" + Json.write(name(mapping)));
            try {
                int retry = Integer.parseInt(in.readLine());
                if (retry < 0) throw new IllegalStateException("unknown rate limit");
                if (retry > 0) throw new RateRejected(retry);
            } catch (IOException ex) { throw new UncheckedIOException(ex); }
        }

        @Override public java.util.stream.Stream<StubMapping> findAllMatchingRequest(
                Request request, Map<String, RequestMatcherExtension> matchers,
                java.util.function.Consumer<SubEvent> subEvents) {
            var matches = super.findAllMatchingRequest(request, matchers, subEvents);
            if (!active || owner != Thread.currentThread()) return matches;
            return matches.filter(m -> m.isIndependentOfScenarioState() || scenarios.mappingMatchesScenarioState(m))
                .peek(this::admit);
        }
    }

    // Validate both listener formats, including loader defaults, before
    // committing a reload. The worker never opens a webhook connection.
    private class Callbacks {
        private final BufferedReader in;
        private final PrintStream out;
        private Set<UUID> ids = Set.of();

        Callbacks(BufferedReader in, PrintStream out) { this.in = in; this.out = out; }

        Set<UUID> validate(List<StubMapping> mappings) {
            var groups = new HashMap<UUID,List<Parameters>>();
            for (var mapping : mappings) {
                var hooks = new ArrayList<Parameters>();
                if (mapping.getServeEventListeners() != null) {
                    for (var listener : mapping.getServeEventListeners()) {
                        if (!"webhook".equals(listener.getName())) continue;
                        if (!listener.shouldFireFor(ServeEventListener.RequestPhase.AFTER_COMPLETE))
                            throw new IllegalArgumentException("webhook must run after completion");
                        hooks.add(listener.getParameters());
                    }
                }
                if (mapping.getPostServeActions() != null) {
                    for (var action : mapping.getPostServeActions())
                        if ("webhook".equals(action.getName())) hooks.add(action.getParameters());
                }
                if (!hooks.isEmpty() && groups.put(mapping.getId(), hooks) != null)
                    throw new IllegalArgumentException("duplicate webhook mapping");
            }
            if (groups.isEmpty()) return Set.of();
            String message = Json.write(groups).replace("\n", "").replace("\r", "");
            if (message.getBytes(StandardCharsets.UTF_8).length > (20 << 20))
                throw new IllegalArgumentException("webhooks too large");
            out.println("@" + message);
            try {
                if (!"ok".equals(in.readLine())) throw new IllegalArgumentException("invalid webhooks");
            } catch (IOException ex) { throw new UncheckedIOException(ex); }
            return Set.copyOf(groups.keySet());
        }

        void snapshot(ServeEvent event) {
            var mapping = event.getStubMapping();
            if (mapping == null || mapping.getId() == null || !ids.contains(mapping.getId())) return;
            var message = requestSnapshot(event.getRequest());
            message.put("mapping", mapping.getId());
            var matcher = mapping.getRequest().getCustomMatcher();
            if (matcher != null) message.put("rows", csv.matches.get(matcher.getParameters()));
            out.println("&" + Json.write(message).replace("\n", "").replace("\r", ""));
        }
    }

    private final Callbacks callbacks;
    // Both WireMock's Handlebars transformer and the final response renderer
    // must see the same snapshot. Never resolve a rendered name on disk.
    private static final class ResponseFiles implements BlobStore {
        private volatile Map<String,byte[]> data = Map.of();
        public java.util.stream.Stream<String> getAllKeys() { return data.keySet().stream(); }
        public Optional<byte[]> get(String key) {
            return Optional.ofNullable(data.get(key)).map(bytes -> bytes.clone());
        }
        public Optional<InputStream> getStream(String key) {
            return Optional.ofNullable(data.get(key)).map(ByteArrayInputStream::new);
        }
        public InputStreamSource getStreamSource(String key) {
            byte[] bytes = Optional.ofNullable(data.get(key)).orElseThrow();
            return () -> new ByteArrayInputStream(bytes);
        }
        public void put(String key, byte[] bytes) { throw new UnsupportedOperationException(); }
        public void remove(String key) { throw new UnsupportedOperationException(); }
        public void clear() { throw new UnsupportedOperationException(); }
    }
    private final ResponseFiles responseFiles = new ResponseFiles();

    private final Limits limits;
    private final CSV csv;
    private final WireMockApp app;
    private final RequestHandler stubs;
    private final DeliveryHandler delivery;
    private final RequestHandler admin;
    private int port;

    public int port() { return port; }
    public void shutdown() { throw new UnsupportedOperationException(); }

    // A client may still be receiving a delayed response when the entry
    // is removed or evicted. Completion must never resurrect that entry.
    private static final class Journal implements RequestJournalStore {
        private static final long MAX_BYTES = 16L << 20;
        private record Item(ServeEvent event, long bytes) {}
        private final LinkedHashMap<UUID,Item> entries = new LinkedHashMap<>();
        private final int limit;
        private long retained;

        Journal(int limit) { this.limit = limit; }

        private static long size(byte[] body, HttpHeaders headers) {
            long bytes = body == null ? 0 : body.length;
            if (headers != null) for (var h : headers.all()) {
                for (var value : h.values()) bytes += 2L * (h.key().length() + value.length()) + 4;
            }
            return bytes;
        }

        private void store(ServeEvent event) {
            var request = event.getRequest();
            var response = event.getResponse();
            var definition = event.getResponseDefinition();
            long bytes = 2L * request.getUrl().length() + size(request.getBody(), request.getHeaders());
            if (response != null) bytes += size(response.getBody(), response.getHeaders());
            if (definition != null) bytes += size(definition.getByteBody(), definition.getHeaders());
            if (bytes > MAX_BYTES) { remove(event.getId()); return; }
            var old = entries.put(event.getId(), new Item(event, bytes));
            retained += bytes - (old == null ? 0 : old.bytes());
            while (entries.size() > limit || retained > MAX_BYTES) removeLast();
        }

        public synchronized void add(ServeEvent event) { store(event); }
        public synchronized void put(UUID id, ServeEvent event) {
            if (id.equals(event.getId()) && entries.containsKey(id)) store(event);
        }
        public synchronized Optional<ServeEvent> get(UUID id) {
            return Optional.ofNullable(entries.get(id)).map(Item::event);
        }
        public synchronized java.util.stream.Stream<ServeEvent> getAll() {
            var copy = new ArrayList<>(entries.values());
            Collections.reverse(copy);
            return copy.stream().map(Item::event);
        }
        public java.util.stream.Stream<UUID> getAllKeys() { return getAll().map(ServeEvent::getId); }
        public synchronized void remove(UUID id) {
            var old = entries.remove(id);
            if (old != null) retained -= old.bytes();
        }
        public synchronized void removeLast() {
            if (!entries.isEmpty()) remove(entries.keySet().iterator().next());
        }
        public synchronized void clear() { entries.clear(); retained = 0; }
    }

    private ExtensionHost(ClassLoader loader, BufferedReader in, PrintStream out) {
        csv = new CSV(in, out);
        callbacks = new Callbacks(in, out);
        proxy = new ProxyClient(in, out);
        var root = new SingleRootFileSource("files") {
            @Override public FileSource child(String name) {
                return name.equals("__files") ? new BlobStoreFileSource(responseFiles) : super.child(name);
            }
        };
        var config = WireMockConfiguration.options().fileSource(root)
            .extensionScanningEnabled(false).stubRequestLoggingDisabled(true)
            .withPermittedSystemKeys("(?!)");
        int journalLimit = Integer.getInteger("supermock.runner.journal", 0);
        if (journalLimit < 0 || journalLimit > 1000) throw new IllegalArgumentException("invalid journal size");
        Integer loggedResponseLimit = Integer.getInteger("supermock.runner.loggedResponseLimit");
        if (loggedResponseLimit != null) {
            if (loggedResponseLimit < 0) throw new IllegalArgumentException("invalid response limit");
            config.maxLoggedResponseSize(loggedResponseLimit);
        }
        if (journalLimit == 0) config.disableRequestJournal();
        else config.maxRequestJournalEntries(journalLimit);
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
        var stores = new DefaultStores(config.filesRoot()) {
            final Journal journal = new Journal(journalLimit);
            @Override public RequestJournalStore getRequestJournalStore() { return journal; }
            final Limits admission = new Limits(getScenariosStore(), in, out);
            @Override public StubMappingStore getStubStore() { return admission; }
            @Override public BlobStore getFilesBlobStore() { return responseFiles; }
        };
        config.withStores(stores);
        limits = stores.admission;
        config.extensions(csv);
        if (proxyEnabled) config.extensions(proxy);
        app = new WireMockApp(config, this);
        if (app.getExtensions().ofType(RequestMatcherExtension.class).get(csv.getName()) != csv)
            throw new IllegalArgumentException("reserved matcher name");
        if (proxyEnabled && !app.getExtensions().ofType(com.github.tomakehurst.wiremock.http.client.HttpClientFactory.class).isEmpty())
            throw new IllegalArgumentException("Runner manages the proxy HTTP client");
        var extensions = app.getExtensions();
        delivery = journalLimit == 0 && !Boolean.getBoolean("supermock.runner.openapi")
                && !Boolean.getBoolean("supermock.runner.graphql")
                && !Boolean.getBoolean("supermock.runner.bodyFiles")
                && extensions.ofType(ServeEventListener.class).isEmpty()
                && extensions.ofType(PostServeAction.class).isEmpty()
            ? null : new DeliveryHandler(app, config, extensions, in, out);
        stubs = delivery == null ? app.buildStubRequestHandler() : delivery;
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

    // WireMock's normal responder completes as soon as it returns to Java.
    // Here it only hands the response to Go. Keep the original event until
    // the HTTP writer finishes, without holding the JVM during a slow stream.
    private class DeliveryHandler extends StubRequestHandler {
        private record Pending(ServeEvent event, Response response, long bytes) {}
        private final Map<Long,Pending> pending = new HashMap<>();
        private long retained, sequence;

        // Standalone registers its own webhook listener even with extension
        // scanning off. Only the Runner dispatcher may send these callbacks.
        private static <T extends Extension> Map<String,T> withoutWebhooks(Map<String,T> all) {
            var filtered = new LinkedHashMap<>(all);
            filtered.remove("webhook");
            return filtered;
        }

        private final BufferedReader in;
        private final PrintStream out;
        private final boolean graphQL = Boolean.getBoolean("supermock.runner.graphql");

        DeliveryHandler(WireMockApp app, WireMockConfiguration config, Extensions extensions,
                        BufferedReader in, PrintStream out) {
            super(app, renderer(config, extensions), app, withoutWebhooks(extensions.ofType(PostServeAction.class)),
                withoutWebhooks(extensions.ofType(ServeEventListener.class)),
                config.requestJournalDisabled()
                    ? new com.github.tomakehurst.wiremock.verification.DisabledRequestJournal()
                    : new com.github.tomakehurst.wiremock.verification.StoreBackedRequestJournal(
                        null, extensions.ofType(RequestMatcherExtension.class), config.getStores().getRequestJournalStore()),
                extensions.ofType(RequestFilter.class).values().stream().filter(RequestFilter::applyToStubs).toList(),
                extensions.ofType(RequestFilterV2.class).values().stream().filter(RequestFilterV2::applyToStubs).toList(),
                config.getStubRequestLoggingDisabled(), config.getDataTruncationSettings(),
                config.getNotMatchedRendererFactory().apply(extensions));
            this.in = in;
            this.out = out;
        }

        // Operate on the filtered request before rendering. A mapped 404 is
        // still a match, and listeners must see the generated response.
        @Override public ServeEvent handleRequest(ServeEvent event) {
            var result = super.handleRequest(event);
            if (!graphQL || !result.isNoExactMatch()) return result;
            var request = result.getRequest();
            var body = request.getBody();
            if (body == null || request.getMethod().equals(RequestMethod.GET)) body = new byte[0];
            // One extra byte signals an oversized request to the shared generator.
            if (body.length > (1 << 20)) body = Arrays.copyOf(body, (1 << 20) + 1);
            var message = Map.of("method", request.getMethod().getName(),
                "url", request.getUrl(), "body", body);
            out.println("%" + Json.write(message).replace("\n", "").replace("\r", ""));
            try {
                var reply = in.readLine();
                if ("miss".equals(reply)) return result;
                return result.withResponseDefinition(Json.read(reply, ResponseDefinition.class));
            } catch (IOException ex) { throw new UncheckedIOException(ex); }
        }

        private static ResponseRenderer renderer(WireMockConfiguration config, Extensions extensions) {
            var stores = config.getStores();
            var clients = extensions.ofType(com.github.tomakehurst.wiremock.http.client.HttpClientFactory.class)
                .values().stream().findFirst().orElse(config.httpClientFactory());
            var browser = config.browserProxySettings();
            var proxy = new ProxyResponseRenderer(config.shouldPreserveHostHeader(), config.proxyHostHeader(),
                stores.getSettingsStore(), config.getStubCorsEnabled(), config.getSupportedProxyEncodings(),
                clients.buildHttpClient(config, true, List.of(), true),
                clients.buildHttpClient(config, browser.trustAllProxyTargets(),
                    browser.trustAllProxyTargets() ? List.of() : browser.trustedProxyTargets(), false));
            return new StubResponseRenderer(stores.getFilesBlobStore(), stores.getSettingsStore(), proxy,
                List.copyOf(extensions.ofType(ResponseTransformer.class).values()),
                List.copyOf(extensions.ofType(ResponseTransformerV2.class).values()));
        }

        boolean busy() { return pending.size() >= 256 || retained >= (32 << 20); }

        @Override protected void afterResponseSent(ServeEvent event, Response response) {
            callbacks.snapshot(event);
            var requestBody = event.getRequest().getBody();
            var responseBody = response.getBody();
            long bytes = (requestBody == null ? 0L : requestBody.length)
                       + (responseBody == null ? 0L : responseBody.length);
            pending.put(++sequence, new Pending(event, response, bytes));
            retained += bytes;
        }

        // WireMock's Timing accepts only a Guava stopwatch. Advance its ticker
        // by the measured write time, excluding delay and JVM queue time.
        private static class WriteClock extends wiremock.com.google.common.base.Ticker {
            long nanos;
            @Override public long read() { return nanos; }
        }

        void complete(long[] receipt) {
            var sent = pending.remove(receipt[0]);
            if (sent == null) throw new IllegalArgumentException("unknown delivery");
            retained -= sent.bytes();
            var clock = new WriteClock();
            var elapsed = wiremock.com.google.common.base.Stopwatch.createStarted(clock);
            clock.nanos = receipt[1];
            sent.event().getTiming().logResponseSendTime(elapsed);
            super.afterResponseSent(sent.event(), sent.response());
        }
    }

    private boolean loaded;
    private Set<UUID> fileMappings = Set.of();
    private static final class MissingLoaderMappings extends IllegalArgumentException {}
    private record Bundle(StubMapping[] mappings, int[] bodyFiles, Map<String,byte[]> files, boolean requireLoaderMappings) {}

    private static void checkChunks(ChunkedDribbleDelay chunks) {
        if (chunks != null && (chunks.getNumberOfChunks() < 1 || chunks.getNumberOfChunks() > 10000
                || chunks.getTotalDuration() < 1 || chunks.getTotalDuration() > 60000))
            throw new IllegalArgumentException();
    }

    private void prepare(StubMapping mapping, boolean allowFile) {
        var response = mapping.getResponse();
        if (response != null) checkChunks(response.getChunkedDribbleDelay());
        if (mapping.getRequest() == null || response == null || (response.specifiesBodyFile() && !allowFile))
            throw new IllegalArgumentException();
        var transformers = response.getTransformers();
        int rewrites = transformers == null ? 0 : Collections.frequency(transformers, REWRITE_PROXY);
        if (rewrites > 1 || (rewrites == 1 && !response.isProxyResponse()))
            throw new IllegalArgumentException();
        if (response.isProxyResponse()) {
            var meta = mapping.getMetadata();
            if (rewrites == 1 && meta != null && Boolean.FALSE.equals(meta.get("supermockRewriteOriginHostname")))
                throw new IllegalArgumentException();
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

    private record FileRequest(String name, boolean templated, boolean literal) {
        static FileRequest from(ResponseDefinition response) {
            var transformers = response.getTransformers();
            var params = response.getTransformerParameters();
            return new FileRequest(response.getBodyFileName(),
                transformers != null && transformers.contains("response-template"),
                params != null && Boolean.TRUE.equals(params.get("disableBodyFileTemplating")));
        }
    }

    private void stageFile(Map<String,byte[]> files, String key, byte[] body, FileRequest request) {
        // Shared static names must have exactly one value for the entire service.
        byte[] previous = files.putIfAbsent(key, body);
        if (previous != null && !Arrays.equals(previous, body))
            throw new IllegalArgumentException("inconsistent response file");
        if (request.templated() && !request.literal())
            app.getExtensions().getTemplateEngine().getUncachedTemplate(new String(body, StandardCharsets.UTF_8));
    }

    private record LoaderFiles(List<Map<String,byte[]>> sets) {}

    private void loadDefaultFiles(List<StubMapping> defaults, Map<String,byte[]> files,
                                  Set<UUID> fileIds, BufferedReader in, PrintStream out) {
        var requests = new ArrayList<FileRequest>();
        var prefixes = new ArrayList<String>();
        for (var mapping : defaults) {
            var response = mapping.getResponse();
            if (!response.specifiesBodyFile()) continue;
            if (requests.size() >= 4096) throw new IllegalArgumentException("too many loader files");
            var request = FileRequest.from(response);
            String prefix = "";
            if (request.name().contains("{{")) {
                if (!request.templated()) throw new IllegalArgumentException("expected response-template");
                // Keep an independent allowlist per mapping. A loader may
                // reuse its mapping instance across resets, so never stack prefixes.
                prefix = ":loader-" + Objects.requireNonNull(mapping.getId()) + "/";
                if (request.name().startsWith(prefix)) {
                    request = new FileRequest(request.name().substring(prefix.length()), true, request.literal());
                } else {
                    mapping.setResponse(ResponseDefinitionBuilder.like(response)
                        .withBodyFile(prefix + request.name()).build());
                }
                app.getExtensions().getTemplateEngine().getUncachedTemplate(prefix + request.name());
            }
            requests.add(request);
            prefixes.add(prefix);
            fileIds.add(mapping.getId());
        }
        if (requests.isEmpty()) return;
        var message = Json.write(requests).replace("\n", "").replace("\r", "");
        if (message.getBytes(StandardCharsets.UTF_8).length > (20 << 20))
            throw new IllegalArgumentException("loader file references too large");
        out.println("~" + message);
        try {
            var reply = in.readLine();
            if (reply == null || reply.equals("invalid")) throw new IllegalArgumentException("invalid loader files");
            var sets = Json.read(reply, LoaderFiles.class).sets();
            if (sets.size() != requests.size()) throw new IllegalArgumentException("incomplete loader files");
            for (int i = 0; i < sets.size(); i++) {
                var request = requests.get(i);
                var set = sets.get(i);
                var prefix = prefixes.get(i);
                if (set.isEmpty() || (prefix.isEmpty() && (set.size() != 1 || !set.containsKey(request.name()))))
                    throw new IllegalArgumentException("invalid loader file set");
                for (var entry : set.entrySet())
                    stageFile(files, prefix + entry.getKey(), entry.getValue(), request);
            }
        } catch (IOException ex) { throw new UncheckedIOException(ex); }
    }

    private void reload(String json, BufferedReader in, PrintStream out) {
        var bundle = json.startsWith("{") ? Json.read(json, Bundle.class)
                : new Bundle(Json.read(json, StubMapping[].class), new int[0], Map.of(), false);
        var mappings = bundle.mappings();
        var nextFiles = new HashMap<String,byte[]>();
        var templates = app.getExtensions().getTemplateEngine();
        for (int i = 0; i < mappings.length; i++) {
            var response = mappings[i].getResponse();
            // A leading colon is reserved for mapping-specific file sets.
            // A static name must have its own validated entry from the host.
            String name = response == null ? null : response.getBodyFileName();
            boolean scoped = name != null && name.startsWith(":" + i + "/");
            prepare(mappings[i], scoped || (name != null && bundle.files().containsKey(i + "/" + name)));
            if (scoped) templates.getUncachedTemplate(name);
        }
        for (var entry : bundle.files().entrySet()) {
            String path = entry.getKey();
            int slash = path.indexOf('/');
            int index = Integer.parseInt(path.substring(0, slash));
            var response = mappings[index].getResponse();
            String key = response.getBodyFileName().startsWith(":")
                ? ":" + path : path.substring(slash + 1);
            stageFile(nextFiles, key, entry.getValue(), FileRequest.from(response));
        }

        // WireMockApp already ran MappingsLoaderExtension on startup. On a
        // changed bundle refresh these defaults before installing local rules.
        // Keep Java objects (including custom matchers) in insertion order for
        // rollback, without calling a potentially stateful loader a second time.
        var scenarios = app.getAllScenarios().getScenarios();
        // resetToDefaultMappings also clears the request journal. A failed
        // reload must restore it in its original insertion order.
        var journal = app.getOptions().getStores().getRequestJournalStore();
        var history = journal.getAll().toList();
        var previous = app.listAllStubMappings().getMappings().stream()
            .sorted(Comparator.comparingLong(StubMapping::getInsertionIndex)).toList();
        try {
            if (loaded) app.resetToDefaultMappings();
            var defaults = app.listAllStubMappings().getMappings();
            if (bundle.requireLoaderMappings() && defaults.isEmpty()) throw new MissingLoaderMappings();
            var files = new HashSet<UUID>();
            for (var mapping : defaults) prepare(mapping, true);
            loadDefaultFiles(defaults, nextFiles, files, in, out);
            // Avoid persisting YAML mappings to the worker's default file
            // source, which would load stale copies during the next reset.
            app.loadMappingsUsing(store -> {
                for (var mapping : mappings) {
                    if (mapping.getId() == null) mapping.setId(UUID.randomUUID());
                    store.addMapping(mapping);
                }
            });
            app.resetScenarios();
            boolean active = limits.validate(mappings, defaults);
            var webhookIDs = callbacks.validate(app.listAllStubMappings().getMappings());
            if (bundle.bodyFiles() != null)
                for (int index : bundle.bodyFiles()) files.add(mappings[index].getId());
            csv.register(mappings, defaults);
            responseFiles.data = Map.copyOf(nextFiles);
            fileMappings = files;
            callbacks.ids = webhookIDs;
            limits.active = active;
            loaded = true;
        } catch (RuntimeException failure) {
            if (loaded) {
                app.resetMappings();
                app.loadMappingsUsing(store -> previous.forEach(store::addMapping));
                journal.clear();
                for (int i = history.size() - 1; i >= 0; i--) journal.add(history.get(i));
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
        if (!isAdmin && delivery != null && delivery.busy()) return Map.of("status", 503);
        Request request;
        try {
            request = withForm(Json.read(json, LoggedRequest.class));
        } catch (IllegalArgumentException malformed) {
            return Map.of("status", 400);
        }
        port = request.getPort();
        var output = new HashMap<String,Object>();
        (isAdmin ? admin : stubs).handle(request, (req, res, attrs) -> {
            // A transformer can also produce an invalid response. Reject it
            // before retaining an event that the Go decoder cannot acknowledge.
            if (res.getStatus() < 200 || res.getStatus() > 599) throw new IllegalArgumentException();
            checkChunks(res.getChunkedDribbleDelay());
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
        if (!isAdmin && delivery != null) {
            output.put("delivery", delivery.sequence);
            var sent = delivery.pending.get(delivery.sequence);
            if (sent != null) {
                output.put("matched", sent.event().getWasMatched());
                var mapping = sent.event().getStubMapping();
                if (mapping != null && mapping.getId() != null && fileMappings.contains(mapping.getId()))
                    output.put("bodyFile", true);
            }
        }
        return output;
    }

    private void run(BufferedReader in, PrintStream out) throws IOException {
        try {
            for (String line; (line = in.readLine()) != null;) {
                try {
                    String message = line.substring(1);
                    if (line.charAt(0) == 'R') {
                        csv.begin();
                        limits.owner = Thread.currentThread();
                        if (proxyEnabled) proxy.owner = Thread.currentThread();
                    }
                    switch (line.charAt(0)) {
                        case 'L' -> { reload(message, in, out); out.println("{\"status\":200}"); }
                        case 'C' -> { delivery.complete(Json.read(message, long[].class)); out.println("{\"status\":204}"); }
                        case 'A', 'R' -> out.println(Json.write(handle(message, line.charAt(0) == 'A'))
                            .replace("\n", "").replace("\r", ""));
                        default -> throw new IllegalArgumentException();
                    }
                } catch (RateRejected rejected) {
                    out.println(Json.write(Map.of("status", 429, "headers", Map.of(
                        "Retry-After", List.of(Integer.toString(rejected.retry)),
                        "Content-Type", List.of("text/plain; charset=utf-8")),
                        "body", "Rate limit exceeded\n".getBytes(StandardCharsets.UTF_8)))
                        .replace("\n", "").replace("\r", ""));
                } catch (Exception ex) {
                    // Exception messages can include credentials or request data.
                    out.println("{\"error\":\"" + ex.getClass().getSimpleName() + "\"}");
                } finally {
                    proxy.rewrite = false;
                    proxy.owner = null;
                    limits.owner = null;
                    csv.end();
                    com.github.tomakehurst.wiremock.common.RequestCache.onRequestEnd();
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
