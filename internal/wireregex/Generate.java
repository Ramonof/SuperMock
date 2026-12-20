import java.lang.Character.UnicodeBlock;
import java.lang.Character.UnicodeScript;
import java.nio.file.*;
import java.util.*;
import java.util.regex.*;

// Build the same character sets used by the reference Runner. Only this
// generator needs Java. Each TSV row shares one range list among aliases.
class Generate {
    private static final class Ranges {
        final Set<String> names = new TreeSet<>();
        final StringBuilder text = new StringBuilder();
        int start = -1, end = -1;

        void add(int cp) {
            if (start < 0 || cp != end + 1) {
                flush();
                start = cp;
            }
            end = cp;
        }

        void flush() {
            if (start < 0) return;
            text.append("\\x{").append(Integer.toHexString(start)).append('}');
            if (end > start) text.append("-\\x{").append(Integer.toHexString(end)).append('}');
            start = -1;
        }
    }

    static String key(String name) {
        return name.toLowerCase(Locale.ROOT).replace("_", "").replace(" ", "");
    }

    // Character has no public enumeration of the four-letter ISO 15924
    // aliases. Ask its public lookup method once at generation time.
    static void aliases(Map<UnicodeScript, Ranges> scripts) {
        char[] code = new char[4];
        for (int i = 0; i < 26*26*26*26; i++) {
            int n = i;
            for (int j = 0; j < 4; j++, n /= 26) code[j] = (char)('a' + n % 26);
            String alias = new String(code);
            try {
                var ranges = scripts.get(UnicodeScript.forName(alias));
                if (ranges != null) ranges.names.add("sc=" + alias);
            } catch (IllegalArgumentException ignored) { }
        }
    }

    public static void main(String[] args) throws Exception {
        if (Runtime.version().feature() != 17) throw new IllegalStateException("use JDK 17");
        var scripts = new EnumMap<UnicodeScript, Ranges>(UnicodeScript.class);
        var blocks = new HashMap<UnicodeBlock, Ranges>();
        var checks = new LinkedHashMap<Matcher, Ranges>();
        for (String name : ("L Lu Ll Lt Lm Lo LC M Mn Mc Me N Nd Nl No Z Zs Zl Zp C Cc Cf Co Cs Cn " +
                "P Pd Ps Pe Pc Po Pi Pf S Sm Sc Sk So " +
                "Lower Upper ASCII Alpha Digit Alnum Punct Graph Print Blank Cntrl XDigit Space " +
                "IsAlphabetic IsIdeographic IsLetter IsLowercase IsUppercase IsTitlecase IsPunctuation " +
                "IsControl IsWhite_Space IsDigit IsHex_Digit IsJoin_Control IsNoncharacter_Code_Point IsAssigned " +
                "javaLowerCase javaUpperCase javaAlphabetic javaIdeographic javaTitleCase javaDigit javaDefined " +
                "javaLetter javaLetterOrDigit javaJavaIdentifierStart javaJavaIdentifierPart " +
                "javaUnicodeIdentifierStart javaUnicodeIdentifierPart javaIdentifierIgnorable " +
                "javaSpaceChar javaWhitespace javaISOControl javaMirrored").split(" ")) {
            var ranges = new Ranges();
            ranges.names.add(name.startsWith("Is") ? "is=" + key(name.substring(2)) : name);
            checks.put(Pattern.compile("\\p{" + name + "}").matcher(""), ranges);
        }
        for (var name : "Lower Upper Alpha Digit Alnum Punct Graph Print Blank Cntrl XDigit Space Word".split(" ")) {
            var ranges = new Ranges();
            ranges.names.add("U=" + name);
            ranges.names.add("is=" + key(name));
            String expression = name.equals("Word") ? "\\w" : "\\p{" + name + "}";
            checks.put(Pattern.compile(expression, Pattern.UNICODE_CHARACTER_CLASS).matcher(""), ranges);
        }
        for (int cp = 0; cp <= Character.MAX_CODE_POINT; cp++) {
            String s = Character.toString(cp);
            scripts.computeIfAbsent(UnicodeScript.of(cp), k -> new Ranges()).add(cp);
            var block = UnicodeBlock.of(cp);
            if (block != null) blocks.computeIfAbsent(block, k -> new Ranges()).add(cp);
            for (var entry : checks.entrySet()) {
                if (entry.getKey().reset(s).matches()) entry.getValue().add(cp);
            }
        }
        scripts.forEach((script, r) -> r.names.add("sc=" + key(script.name())));
        blocks.forEach((block, r) -> r.names.add("blk=" + key(block.toString())));
        for (var name : List.of("Greek and Coptic", "Combining Diacritical Marks for Symbols", "Cyrillic Supplement"))
            blocks.get(UnicodeBlock.forName(name)).names.add("blk=" + key(name));
        aliases(scripts);
        var groups = new TreeMap<String, Set<String>>();
        var all = new ArrayList<>(checks.values());
        all.addAll(scripts.values());
        all.addAll(blocks.values());
        for (var ranges : all) {
            ranges.flush();
            if (ranges.text.isEmpty()) throw new IllegalStateException(ranges.names.toString());
            groups.computeIfAbsent(ranges.text.toString(), k -> new TreeSet<>()).addAll(ranges.names);
        }
        var output = new StringBuilder();
        groups.forEach((chars, names) -> output.append(String.join(" ", names)).append('\t').append(chars).append('\n'));
        Files.writeString(Path.of("properties.tsv"), output);
        System.out.println(scripts.size() + " scripts, " + blocks.size() + " blocks, " + checks.size() + " properties");
    }
}
