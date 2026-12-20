import java.nio.file.Files;
import java.nio.file.Path;
import java.security.cert.CertificateFactory;
import javax.xml.crypto.dsig.XMLSignature;
import javax.xml.crypto.dsig.XMLSignatureFactory;
import javax.xml.crypto.dsig.dom.DOMValidateContext;
import javax.xml.parsers.DocumentBuilderFactory;
import org.w3c.dom.Element;

public class VerifyMockSAML {
    public static void main(String[] args) throws Exception {
        var factory = DocumentBuilderFactory.newInstance();
        factory.setNamespaceAware(true);
        factory.setFeature("http://apache.org/xml/features/disallow-doctype-decl", true);
        var doc = factory.newDocumentBuilder().parse(Path.of(args[0]).toFile());
        var signatures = doc.getElementsByTagNameNS(XMLSignature.XMLNS, "Signature");
        if (signatures.getLength() != 2) throw new Exception("Expected two signatures");
        try (var stream = Files.newInputStream(Path.of(args[1]))) {
            var key = CertificateFactory.getInstance("X.509").generateCertificate(stream).getPublicKey();
            for (int i = 0; i < signatures.getLength(); i++) {
                var node = signatures.item(i);
                var parent = (Element)node.getParentNode();
                var context = new DOMValidateContext(key, node);
                context.setIdAttributeNS(parent, null, "ID");
                var signature = XMLSignatureFactory.getInstance("DOM").unmarshalXMLSignature(context);
                var references = signature.getSignedInfo().getReferences();
                if (references.size() != 1 ||
                    !references.get(0).getURI().equals("#" + parent.getAttribute("ID")) ||
                    !signature.validate(context))
                    throw new Exception("Invalid signature on " + parent.getLocalName());
            }
        }
    }
}
