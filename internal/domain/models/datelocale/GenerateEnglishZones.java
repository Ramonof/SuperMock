import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Path;
import java.time.ZoneId;
import java.time.format.DateTimeFormatter;
import java.time.format.DateTimeParseException;
import java.time.format.TextStyle;
import java.util.Locale;
import java.util.TimeZone;
import java.util.TreeMap;

// A full zone name can denote several regions. Use the region chosen by
// the same JDK 17 formatter that parses WireMock's English date templates.
class GenerateEnglishZones {
    static final DateTimeFormatter FORMAT = DateTimeFormatter.ofPattern("zzzz", Locale.US);
    static final TreeMap<String,String> regions = new TreeMap<>();

    static void add(String label) {
        if (!label.contains(" ")) return;
        try {
            String id = FORMAT.parse(label, ZoneId::from).getId();
            if (id.contains("/")) regions.put(label, id);
        } catch (DateTimeParseException ignored) {
            // Display-only labels are not valid inputs to the JDK formatter.
        }
    }

    public static void main(String[] args) throws Exception {
        for (String id : ZoneId.getAvailableZoneIds()) {
            TimeZone zone = TimeZone.getTimeZone(id);
            add(zone.getDisplayName(false, TimeZone.LONG, Locale.US));
            add(zone.getDisplayName(true, TimeZone.LONG, Locale.US));
            add(ZoneId.of(id).getDisplayName(TextStyle.FULL, Locale.US));
        }
        var data = new StringBuilder();
        regions.forEach((label, id) -> data.append(label).append('\t').append(id).append('\n'));
        Files.writeString(Path.of("english_zones.tsv"), data, StandardCharsets.UTF_8);
    }
}
