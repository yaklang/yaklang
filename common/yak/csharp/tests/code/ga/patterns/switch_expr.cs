namespace Ga.Patterns {
    public class GaPatternsSwitchExpr {
        public static int Map(int n) => n switch { 0 => 1, 1 => 2, _ => 9 };
        public static string Classify(object value) => value switch {
            null or false => "empty",
            string or char => "text",
            int and (>= 0 and < 10) => "digit",
            int or long => "integer",
            _ => "other"
        };
        public static bool Allowed(int n) => n is not (2 or 4) and not < 0;
        public static bool Flag(int n, bool enabled) => n is 1 or 3 && enabled;
        public static string Name(int n) => n switch {
            < 0 => "negative",
            > 100 => "large",
            >= 50 and <= 100 => "medium",
            (1 + 2) or 5 => "small",
            _ => "unknown"
        };
    }
}
