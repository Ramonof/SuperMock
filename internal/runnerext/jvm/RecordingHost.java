import com.github.tomakehurst.wiremock.common.Json;
import com.github.tomakehurst.wiremock.core.Container;
import com.github.tomakehurst.wiremock.core.WireMockApp;
import com.github.tomakehurst.wiremock.core.WireMockConfiguration;
import com.github.tomakehurst.wiremock.extension.Extension;
import com.github.tomakehurst.wiremock.extension.ExtensionFactory;
import com.github.tomakehurst.wiremock.extension.Parameters;
import com.github.tomakehurst.wiremock.extension.StubMappingTransformer;
import com.github.tomakehurst.wiremock.store.files.BlobStoreFileSource;
import com.github.tomakehurst.wiremock.stubbing.StubMapping;
import java.io.*;
import java.net.URL;
import java.net.URLClassLoader;
import java.nio.charset.StandardCharsets;
import java.nio.file.Path;
import java.util.Arrays;
import java.util.ServiceLoader;
import java.util.jar.JarFile;

// One invocation per batch. No network listener, user-supplied class names or
// shared state between projects. WireMock controls registration order and scope.
class RecordingHost implements Container {
    public int port() { return 0; }
    public void shutdown() { throw new UnsupportedOperationException(); }

    private void run(ClassLoader loader, BufferedReader input, PrintStream output) throws Exception {
        var config = WireMockConfiguration.options().usingFilesUnderDirectory("files")
            .extensionScanningEnabled(false).stubRequestLoggingDisabled(true)
            .disableRequestJournal().withPermittedSystemKeys("(?!)");
        for (var extension : ServiceLoader.load(Extension.class, loader))
            config.extensions(extension);
        for (var factory : ServiceLoader.load(ExtensionFactory.class, loader))
            if (factory.isLoadable()) config.extensionFactories(factory);
        var app = new WireMockApp(config, this);
        try {
            var registered = app.getExtensions().ofType(StubMappingTransformer.class).values();
            if (registered.isEmpty()) throw new IllegalStateException("no recording transformers");
            var names = Arrays.asList(Json.read(input.readLine(), String[].class));
            var parameters = Json.read(input.readLine(), Parameters.class);
            var files = new BlobStoreFileSource(config.getStores().getFilesBlobStore());
            output.print("[");
            boolean first = true;
            for (String line; (line = input.readLine()) != null;) {
                var transformed = StubMapping.buildFrom(line);
                for (var transformer : registered) {
                    if (transformer.applyGlobally() || names.contains(transformer.getName()))
                        transformed = transformer.transform(transformed, files, parameters);
                }
                if (!first) output.print(",");
                output.print(Json.write(transformed));
                first = false;
            }
            output.println("]");
        } finally {
            app.getExtensions().stopAll();
            config.getStores().stop();
        }
    }

    public static void main(String[] args) throws Exception {
        var output = new PrintStream(System.out, true, StandardCharsets.UTF_8);
        var input = new BufferedReader(new InputStreamReader(System.in, StandardCharsets.UTF_8));
        System.setOut(System.err);
        System.setIn(InputStream.nullInputStream());
        var jars = new URL[args.length];
        for (int i = 0; i < args.length; i++) {
            try (var jar = new JarFile(args[i])) {
                var manifest = jar.getManifest();
                if (manifest != null && manifest.getMainAttributes().getValue("Class-Path") != null)
                    throw new IllegalArgumentException("supply dependencies in the extensions directory");
            }
            jars[i] = Path.of(args[i]).toUri().toURL();
        }
        try (var loader = new URLClassLoader(jars, Extension.class.getClassLoader())) {
            Thread.currentThread().setContextClassLoader(loader);
            new RecordingHost().run(loader, input, output);
        }
    }
}
