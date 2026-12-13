import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Path;
import java.text.DecimalFormat;
import java.text.DecimalFormatSymbols;
import java.text.NumberFormat;
import java.util.Map;
import java.util.Locale;
import java.util.TreeMap;
import java.util.TreeSet;

// Build the bundled locale table from the CLDR data supplied by the JDK.
class Generate {
    public static void main(String[] args) throws Exception {
        Map<String, TreeSet<String>> profiles = new TreeMap<>();
        for (Locale locale : NumberFormat.getAvailableLocales()) {
            var decimal = (DecimalFormat) NumberFormat.getNumberInstance(locale);
            var percent = (DecimalFormat) NumberFormat.getPercentInstance(locale);
            var money = (DecimalFormat) NumberFormat.getCurrencyInstance(locale);
            DecimalFormatSymbols s = decimal.getDecimalFormatSymbols();
            String profile = String.join("\t", decimal.toPattern(), percent.toPattern(), money.toPattern(),
                String.valueOf(s.getZeroDigit()), String.valueOf(s.getDecimalSeparator()),
                String.valueOf(s.getGroupingSeparator()), new DecimalFormat("-0", s).getPositivePrefix(),
                new DecimalFormat("%0", s).getPositivePrefix(), new DecimalFormat("‰0", s).getPositivePrefix(), s.getCurrencySymbol(),
                s.getInternationalCurrencySymbol(), String.valueOf(s.getMonetaryDecimalSeparator()),
                String.valueOf(s.getMonetaryGroupingSeparator()), s.getExponentSeparator());
            profiles.computeIfAbsent(profile, k -> new TreeSet<>()).add(locale.toLanguageTag());
        }
        var table = new StringBuilder();
        profiles.forEach((profile, tags) -> table.append(String.join(" ", tags)).append('\t').append(profile).append('\n'));
        Files.writeString(Path.of("locales.tsv"), table, StandardCharsets.UTF_8);
    }
}
