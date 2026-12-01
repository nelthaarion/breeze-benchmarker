package bench;

import java.util.ArrayList;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;

/**
 * Minimal JSON codec (JDK only) for the harness: it parses the direct-driver command and the
 * request bodies, and writes the fixed response shapes. It is deliberately small: the harness
 * only ever exchanges plain ASCII-safe JSON of known schema, so number/depth edge cases of a
 * general-purpose parser are out of scope.
 */
public final class Json {
    private Json() {}

    // ---------------------------------------------------------------- parse

    public static Object parse(String text) {
        P p = new P(text);
        p.ws();
        Object v = p.value();
        p.ws();
        if (!p.eof()) {
            throw new IllegalArgumentException("trailing JSON content at " + p.pos);
        }
        return v;
    }

    private static final class P {
        final String s;
        int pos;

        P(String s) { this.s = s; }

        boolean eof() { return pos >= s.length(); }

        char peek() {
            if (eof()) {
                throw new IllegalArgumentException("unexpected end of JSON");
            }
            return s.charAt(pos);
        }

        void ws() {
            while (!eof() && Character.isWhitespace(s.charAt(pos))) {
                pos++;
            }
        }

        Object value() {
            switch (peek()) {
                case '{': return object();
                case '[': return array();
                case '"': return string();
                case 't': expect("true"); return Boolean.TRUE;
                case 'f': expect("false"); return Boolean.FALSE;
                case 'n': expect("null"); return null;
                default: return number();
            }
        }

        Map<String, Object> object() {
            pos++; // {
            Map<String, Object> out = new LinkedHashMap<>();
            ws();
            if (peek() == '}') { pos++; return out; }
            while (true) {
                ws();
                String key = string();
                ws();
                if (peek() != ':') {
                    throw new IllegalArgumentException("expected ':' at " + pos);
                }
                pos++;
                ws();
                out.put(key, value());
                ws();
                if (peek() == ',') { pos++; continue; }
                if (peek() == '}') { pos++; return out; }
                throw new IllegalArgumentException("expected ',' or '}' at " + pos);
            }
        }

        List<Object> array() {
            pos++; // [
            List<Object> out = new ArrayList<>();
            ws();
            if (peek() == ']') { pos++; return out; }
            while (true) {
                ws();
                out.add(value());
                ws();
                if (peek() == ',') { pos++; continue; }
                if (peek() == ']') { pos++; return out; }
                throw new IllegalArgumentException("expected ',' or ']' at " + pos);
            }
        }

        String string() {
            if (peek() != '"') {
                throw new IllegalArgumentException("expected string at " + pos);
            }
            pos++;
            StringBuilder out = new StringBuilder();
            while (!eof()) {
                char c = s.charAt(pos++);
                if (c == '"') {
                    return out.toString();
                }
                if (c == '\\') {
                    if (eof()) {
                        break;
                    }
                    char e = s.charAt(pos++);
                    switch (e) {
                        case '"': out.append('"'); break;
                        case '\\': out.append('\\'); break;
                        case '/': out.append('/'); break;
                        case 'b': out.append('\b'); break;
                        case 'f': out.append('\f'); break;
                        case 'n': out.append('\n'); break;
                        case 'r': out.append('\r'); break;
                        case 't': out.append('\t'); break;
                        case 'u':
                            if (pos + 4 > s.length()) {
                                throw new IllegalArgumentException("bad \\u escape at " + pos);
                            }
                            out.append((char) Integer.parseInt(s.substring(pos, pos + 4), 16));
                            pos += 4;
                            break;
                        default:
                            throw new IllegalArgumentException("bad escape '\\" + e + "'");
                    }
                } else {
                    out.append(c);
                }
            }
            throw new IllegalArgumentException("unterminated string");
        }

        Object number() {
            int start = pos;
            if (peek() == '-') {
                pos++;
            }
            boolean fp = false;
            while (!eof()) {
                char c = s.charAt(pos);
                if (Character.isDigit(c)) {
                    pos++;
                } else if (c == '.' || c == 'e' || c == 'E' || c == '+' || c == '-') {
                    fp = true;
                    pos++;
                } else {
                    break;
                }
            }
            String n = s.substring(start, pos);
            if (n.isEmpty() || n.equals("-")) {
                throw new IllegalArgumentException("bad number at " + start);
            }
            return fp ? (Object) Double.parseDouble(n) : (Object) Long.parseLong(n);
        }

        void expect(String word) {
            if (!s.startsWith(word, pos)) {
                throw new IllegalArgumentException("expected " + word + " at " + pos);
            }
            pos += word.length();
        }
    }

    // ---------------------------------------------------------------- write

    public static String write(Object v) {
        StringBuilder out = new StringBuilder();
        writeValue(out, v);
        return out.toString();
    }

    private static void writeValue(StringBuilder out, Object v) {
        if (v == null) {
            out.append("null");
        } else if (v instanceof String) {
            writeString(out, (String) v);
        } else if (v instanceof Boolean) {
            out.append(v);
        } else if (v instanceof Double || v instanceof Float) {
            double d = ((Number) v).doubleValue();
            if (d == Math.rint(d) && Math.abs(d) < 1e15) {
                out.append((long) d);
            } else {
                out.append(d);
            }
        } else if (v instanceof Number) {
            out.append(v);
        } else if (v instanceof Map) {
            out.append('{');
            boolean first = true;
            for (Map.Entry<?, ?> e : ((Map<?, ?>) v).entrySet()) {
                if (!first) {
                    out.append(',');
                }
                first = false;
                writeString(out, String.valueOf(e.getKey()));
                out.append(':');
                writeValue(out, e.getValue());
            }
            out.append('}');
        } else if (v instanceof List) {
            out.append('[');
            boolean first = true;
            for (Object o : (List<?>) v) {
                if (!first) {
                    out.append(',');
                }
                first = false;
                writeValue(out, o);
            }
            out.append(']');
        } else if (v instanceof int[]) {
            out.append('[');
            for (int i = 0; i < ((int[]) v).length; i++) {
                if (i > 0) {
                    out.append(',');
                }
                out.append(((int[]) v)[i]);
            }
            out.append(']');
        } else {
            throw new IllegalArgumentException("cannot serialise " + v.getClass());
        }
    }

    private static void writeString(StringBuilder out, String s) {
        out.append('"');
        for (int i = 0; i < s.length(); i++) {
            char c = s.charAt(i);
            switch (c) {
                case '"': out.append("\\\""); break;
                case '\\': out.append("\\\\"); break;
                case '\b': out.append("\\b"); break;
                case '\f': out.append("\\f"); break;
                case '\n': out.append("\\n"); break;
                case '\r': out.append("\\r"); break;
                case '\t': out.append("\\t"); break;
                default:
                    if (c < 0x20) {
                        out.append(String.format("\\u%04x", (int) c));
                    } else {
                        out.append(c);
                    }
            }
        }
        out.append('"');
    }
}
