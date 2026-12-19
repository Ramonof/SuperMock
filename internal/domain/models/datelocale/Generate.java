import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Path;
import java.time.DayOfWeek;
import java.time.Month;
import java.time.chrono.IsoChronology;
import java.time.format.DateTimeFormatterBuilder;
import java.time.format.FormatStyle;
import java.time.format.TextStyle;
import java.time.temporal.WeekFields;
import java.text.DateFormatSymbols;
import java.util.*;

// Generate with JDK 17's CLDR provider. Use ISO calendar patterns even when
// the region defaults to a different calendar. Group identical profiles.
class Generate {
    public static void main(String[] args) throws Exception {
        var profiles = new TreeMap<String, TreeSet<String>>();
        for (Locale locale : DateFormatSymbols.getAvailableLocales()) {
            var row = new ArrayList<String>();
            for (FormatStyle date : FormatStyle.values()) {
                row.add(DateTimeFormatterBuilder.getLocalizedDateTimePattern(date, null, IsoChronology.INSTANCE, locale));
                for (FormatStyle time : FormatStyle.values())
                    row.add(DateTimeFormatterBuilder.getLocalizedDateTimePattern(date, time, IsoChronology.INSTANCE, locale));
            }
            for (TextStyle style : List.of(TextStyle.SHORT, TextStyle.FULL, TextStyle.SHORT_STANDALONE, TextStyle.FULL_STANDALONE))
                for (Month month : Month.values()) row.add(month.getDisplayName(style, locale));
            for (TextStyle style : List.of(TextStyle.SHORT, TextStyle.FULL, TextStyle.SHORT_STANDALONE, TextStyle.FULL_STANDALONE))
                for (int i = 0; i < 7; i++) row.add(DayOfWeek.of(i == 0 ? 7 : i).getDisplayName(style, locale));
            row.addAll(Arrays.asList(DateFormatSymbols.getInstance(locale).getAmPmStrings()));
            for (var era : java.time.chrono.IsoEra.values()) row.add(era.getDisplayName(TextStyle.SHORT, locale));
            var periods = new ArrayList<String>();
            if (row.stream().anyMatch(v -> v.contains("B"))) {
                var formatter = java.time.format.DateTimeFormatter.ofPattern("B", locale);
                String previous = "";
                for (int i = 0; i < 1440; i++) {
                    String value = java.time.LocalTime.of(i / 60, i % 60).format(formatter);
                    if (!value.equals(previous)) periods.add(i + ":" + value);
                    previous = value;
                }
            }
            for (TextStyle style : List.of(TextStyle.FULL, TextStyle.NARROW))
                for (var era : java.time.chrono.IsoEra.values()) row.add(era.getDisplayName(style, locale));
            row.add(String.join("|", periods));
            var week = WeekFields.of(locale);
            row.add(Integer.toString(week.getFirstDayOfWeek().getValue() % 7));
            row.add(Integer.toString(week.getMinimalDaysInFirstWeek()));
            if (row.size() != 107 || row.stream().anyMatch(v -> v.matches(".*[\\t\\n\\r].*")))
                throw new IllegalArgumentException(locale.toLanguageTag());
            profiles.computeIfAbsent(String.join("\t", row), k -> new TreeSet<>()).add(locale.toLanguageTag());
        }
        var data = new StringBuilder();
        profiles.forEach((row, tags) -> data.append(String.join(" ", tags)).append('\t').append(row).append('\n'));
        Files.writeString(Path.of("locales.tsv"), data, StandardCharsets.UTF_8);
    }
}
