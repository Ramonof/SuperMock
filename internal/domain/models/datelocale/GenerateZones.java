import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Path;
import java.text.DateFormatSymbols;
import java.time.ZoneId;
import java.util.*;
import java.util.zip.ZipEntry;
import java.util.zip.ZipOutputStream;

// Generate with JDK 17 and CLDR. Store offsets alongside the labels so the
// runtime can detect historical offsets or rule changes unknown to this JDK.
class GenerateZones {
    public static void main(String[] args) throws Exception {
        var profiles = new TreeMap<String, TreeSet<String>>();
        var zones = new TreeSet<>(ZoneId.getAvailableZoneIds()).stream()
            .map(TimeZone::getTimeZone).toList();
        for (Locale locale : DateFormatSymbols.getAvailableLocales()) {
            var rows = new TreeMap<String, StringJoiner>();
            for (TimeZone zone : zones) {
                add(rows, zone, locale, false);
                if (zone.useDaylightTime()) add(rows, zone, locale, true);
            }
            var data = new StringBuilder();
            rows.forEach((fields, ids) -> data.append(fields).append('\t').append(ids).append('\n'));
            profiles.computeIfAbsent(data.toString(), k -> new TreeSet<>()).add(locale.toLanguageTag());
        }
        try (var out = new ZipOutputStream(Files.newOutputStream(Path.of("zones.zip")))) {
            for (var entry : profiles.entrySet()) {
                var profile = new ZipEntry(String.join(" ", entry.getValue()));
                profile.setTimeLocal(java.time.LocalDateTime.of(2000, 1, 1, 0, 0));
                out.putNextEntry(profile);
                out.write(entry.getKey().getBytes(StandardCharsets.UTF_8));
                out.closeEntry();
            }
        }
        System.out.printf("%d zone IDs, %d distinct profiles%n", zones.size(), profiles.size());
    }

    static void add(Map<String, StringJoiner> rows, TimeZone zone, Locale locale, boolean dst) {
        int offset = (zone.getRawOffset() + (dst ? zone.getDSTSavings() : 0)) / 1000;
        String shortName = zone.getDisplayName(dst, TimeZone.SHORT, locale);
        String longName = zone.getDisplayName(dst, TimeZone.LONG, locale);
        String key = offset + "\t" + shortName + "\t" + longName;
        if (shortName.isBlank() || longName.isBlank() || key.chars().filter(c -> c == '\t').count() != 2
                || key.contains("\n") || key.contains("\r")) throw new IllegalArgumentException(key);
        rows.computeIfAbsent(key, k -> new StringJoiner(" ")).add(zone.getID());
    }
}
