package fixture;
import com.github.tomakehurst.wiremock.client.ResponseDefinitionBuilder;
import com.github.tomakehurst.wiremock.common.FileSource;
import com.github.tomakehurst.wiremock.extension.Extension;
import com.github.tomakehurst.wiremock.extension.ExtensionFactory;
import com.github.tomakehurst.wiremock.extension.WireMockServices;
import com.github.tomakehurst.wiremock.extension.Parameters;
import java.util.List;
import com.github.tomakehurst.wiremock.extension.StubMappingTransformer;
import com.github.tomakehurst.wiremock.stubbing.StubMapping;

public class RecordingFixture extends StubMappingTransformer {
    private boolean started;
    public String getName() { return "modify-response-header"; }
    public boolean applyGlobally() { return false; }
    public void start() { started = true; }
    public StubMapping transform(StubMapping mapping, FileSource files, Parameters params) {
        if (!started || System.getenv("WMC_API_TOKEN") != null) throw new IllegalStateException();
        String value = params.getString("headerValue");
        System.out.println("plugin output");
        if ("fail".equals(value)) throw new IllegalArgumentException("private failure");
        mapping.setResponse(ResponseDefinitionBuilder.like(mapping.getResponse()).but()
            .withHeader("X-Captured", value).build());
        return mapping;
    }
    public static class Factory implements ExtensionFactory {
        public List<Extension> create(WireMockServices services) {
            if (services.getStores() == null) throw new IllegalStateException();
            return List.of(new Global());
        }
    }

    public static class Global extends StubMappingTransformer {
        public String getName() { return "rename"; }
        public boolean applyGlobally() { return true; }
        public StubMapping transform(StubMapping m, FileSource files, Parameters params) {
            m.setName("recorded " + m.getRequest().getUrl());
            return m;
        }
    }
}
