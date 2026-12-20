import com.github.tomakehurst.wiremock.admin.*;
import com.github.tomakehurst.wiremock.admin.tasks.NotFoundAdminTask;
import com.github.tomakehurst.wiremock.common.Json;
import com.github.tomakehurst.wiremock.core.*;
import com.github.tomakehurst.wiremock.extension.*;
import com.github.tomakehurst.wiremock.extension.requestfilter.*;
import com.github.tomakehurst.wiremock.http.*;
import com.github.tomakehurst.wiremock.stubbing.StubMapping;
import com.github.tomakehurst.wiremock.verification.LoggedRequest;
import java.io.*;
import java.net.URL;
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
            if (name.startsWith("com.github.tomakehurst.wiremock.")) {
                try {
                    return Extension.class.getClassLoader().loadClass(name);
                } catch (ClassNotFoundException absent) {
                    // A plugin may also declare its own classes in this namespace.
                }
            }
            return super.loadClass(name, resolve);
        }
    }

    private final WireMockApp app;
    private final RequestHandler stubs;
    private final RequestHandler admin;
    private int port;

    public int port() { return port; }
    public void shutdown() { throw new UnsupportedOperationException(); }

    private ExtensionHost(ClassLoader loader) {
        var config = WireMockConfiguration.options().usingFilesUnderDirectory("files")
            .extensionScanningEnabled(false).stubRequestLoggingDisabled(true)
            .disableRequestJournal().withPermittedSystemKeys("(?!)");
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
        app = new WireMockApp(config, this);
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

    private StubMapping[] current = new StubMapping[0];

    private void install(StubMapping[] mappings) {
        app.resetMappings();
        for (var mapping : mappings) app.addStubMapping(mapping);
        app.resetScenarios();
    }

    private void reload(String json) {
        var mappings = Json.read(json, StubMapping[].class);
        for (var mapping : mappings) {
            var response = mapping.getResponse();
            if (response != null && response.getChunkedDribbleDelay() != null) {
                var chunks = response.getChunkedDribbleDelay();
                if (chunks.getNumberOfChunks() < 1 || chunks.getNumberOfChunks() > 10000
                        || chunks.getTotalDuration() < 1 || chunks.getTotalDuration() > 60000)
                    throw new IllegalArgumentException();
            }
            if (mapping.getRequest() == null || response == null || response.isProxyResponse()
                    || response.specifiesBodyFile()) throw new IllegalArgumentException();
        }
        try {
            install(mappings);
            current = mappings;
        } catch (RuntimeException failure) {
            install(current);
            throw failure;
        }
    }

    private Map<String,Object> handle(String json, boolean isAdmin) {
        var request = Json.read(json, LoggedRequest.class);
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
                    switch (line.charAt(0)) {
                        case 'L' -> { reload(message); out.println("{\"status\":200}"); }
                        case 'A', 'R' -> out.println(Json.write(handle(message, line.charAt(0) == 'A'))
                            .replace("\n", "").replace("\r", ""));
                        default -> throw new IllegalArgumentException();
                    }
                } catch (Exception ex) {
                    // Exception messages can include credentials or request data.
                    out.println("{\"error\":\"" + ex.getClass().getSimpleName() + "\"}");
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
            new ExtensionHost(loader).run(in, out);
        }
    }
}
