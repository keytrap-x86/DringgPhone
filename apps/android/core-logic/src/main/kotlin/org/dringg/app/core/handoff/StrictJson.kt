package org.dringg.app.core.handoff

/**
 * A small, strict JSON reader for the handoff endpoints. It is pure Kotlin so the JVM tests and the device run exactly the
 * same parser (Android's bundled org.json and the org.json test artifact differ on duplicate keys and trailing data).
 *
 * Refused: duplicate keys (the object that has them), trailing data, unescaped control characters, invalid escapes or UTF-16 surrogates, leading
 * zeros, more than [MAX_DEPTH] levels. Numbers are kept as their text: the readers decide which forms they accept.
 */
internal sealed interface JsonValue {
    /** [duplicate]: a key appeared twice; the readers refuse this object (and only this one). */
    class Obj(val fields: Map<String, JsonValue>, val duplicate: Boolean = false) : JsonValue
    class Arr(val items: List<JsonValue>) : JsonValue
    class Str(val value: String) : JsonValue
    class Num(val text: String) : JsonValue
    class Bool(val value: Boolean) : JsonValue
    data object Null : JsonValue
}

internal class JsonException : Exception("invalid JSON") {
    override fun fillInStackTrace(): Throwable = this
}

internal object StrictJson {
    const val MAX_DEPTH = 16

    fun parse(text: String): JsonValue {
        val p = Parser(text)
        p.ws()
        val v = p.value(0)
        p.ws()
        if (p.i != text.length) throw JsonException()
        return v
    }

    private class Parser(val s: String) {
        var i = 0

        fun ws() {
            while (i < s.length && (s[i] == ' ' || s[i] == '\t' || s[i] == '\n' || s[i] == '\r')) i++
        }

        fun value(depth: Int): JsonValue {
            if (depth > MAX_DEPTH || i >= s.length) throw JsonException()
            return when (s[i]) {
                '{' -> obj(depth)
                '[' -> arr(depth)
                '"' -> JsonValue.Str(string())
                't' -> literal("true", JsonValue.Bool(true))
                'f' -> literal("false", JsonValue.Bool(false))
                'n' -> literal("null", JsonValue.Null)
                else -> number()
            }
        }

        private fun literal(word: String, v: JsonValue): JsonValue {
            if (!s.startsWith(word, i)) throw JsonException()
            i += word.length
            return v
        }

        private fun obj(depth: Int): JsonValue {
            i++ // {
            val fields = LinkedHashMap<String, JsonValue>()
            ws()
            if (i < s.length && s[i] == '}') { i++; return JsonValue.Obj(fields) }
            var duplicate = false
            while (true) {
                ws()
                if (i >= s.length || s[i] != '"') throw JsonException()
                val key = string()
                ws()
                if (i >= s.length || s[i] != ':') throw JsonException()
                i++
                ws()
                val v = value(depth + 1)
                if (fields.put(key, v) != null) duplicate = true
                ws()
                if (i >= s.length) throw JsonException()
                when (s[i]) {
                    ',' -> i++
                    '}' -> { i++; return JsonValue.Obj(fields, duplicate) }
                    else -> throw JsonException()
                }
            }
        }

        private fun arr(depth: Int): JsonValue {
            i++ // [
            val items = ArrayList<JsonValue>()
            ws()
            if (i < s.length && s[i] == ']') { i++; return JsonValue.Arr(items) }
            while (true) {
                ws()
                items += value(depth + 1)
                ws()
                if (i >= s.length) throw JsonException()
                when (s[i]) {
                    ',' -> i++
                    ']' -> { i++; return JsonValue.Arr(items) }
                    else -> throw JsonException()
                }
            }
        }

        private fun string(): String {
            i++ // opening quote
            val out = StringBuilder()
            while (true) {
                if (i >= s.length) throw JsonException()
                val c = s[i++]
                when {
                    c == '"' -> break
                    c == '\\' -> {
                        if (i >= s.length) throw JsonException()
                        when (s[i++]) {
                            '"' -> out.append('"'); '\\' -> out.append('\\'); '/' -> out.append('/')
                            'b' -> out.append('\b'); 'f' -> out.append('\u000C'); 'n' -> out.append('\n')
                            'r' -> out.append('\r'); 't' -> out.append('\t')
                            'u' -> out.append(hex4())
                            else -> throw JsonException()
                        }
                    }
                    c.code < 0x20 -> throw JsonException()
                    else -> out.append(c)
                }
            }
            // Lone surrogates (from \u escapes or the input) are not text.
            var k = 0
            while (k < out.length) {
                val ch = out[k]
                if (Character.isHighSurrogate(ch)) {
                    if (k + 1 >= out.length || !Character.isLowSurrogate(out[k + 1])) throw JsonException()
                    k += 2
                } else if (Character.isLowSurrogate(ch)) {
                    throw JsonException()
                } else {
                    k++
                }
            }
            return out.toString()
        }

        private fun hex4(): Char {
            if (i + 4 > s.length) throw JsonException()
            var v = 0
            repeat(4) {
                val d = Character.digit(s[i++], 16)
                if (d < 0) throw JsonException()
                v = v * 16 + d
            }
            return v.toChar()
        }

        private fun number(): JsonValue {
            val start = i
            if (i < s.length && s[i] == '-') i++
            if (i >= s.length) throw JsonException()
            if (s[i] == '0') {
                i++
            } else if (s[i] in '1'..'9') {
                while (i < s.length && s[i] in '0'..'9') i++
            } else {
                throw JsonException()
            }
            if (i < s.length && s[i] == '.') {
                i++
                val f = i
                while (i < s.length && s[i] in '0'..'9') i++
                if (i == f) throw JsonException()
            }
            if (i < s.length && (s[i] == 'e' || s[i] == 'E')) {
                i++
                if (i < s.length && (s[i] == '+' || s[i] == '-')) i++
                val e = i
                while (i < s.length && s[i] in '0'..'9') i++
                if (i == e) throw JsonException()
            }
            return JsonValue.Num(s.substring(start, i))
        }
    }
}

/**
 * Typed field access to one JSON object, in the style of the desktop client's reader: every accessor marks its key as
 * read, a wrong type or a missing key fails the object, and [denyUnknown] fails it when a key was never read.
 */
internal class JsonFields private constructor(private val fields: Map<String, JsonValue>) {
    private val read = HashSet<String>()
    var failed = false
        private set

    fun fail() { failed = true }

    private fun take(key: String): JsonValue? {
        read += key
        val v = fields[key]
        if (v == null) failed = true
        return v
    }

    fun has(key: String): Boolean = fields.containsKey(key)

    fun str(key: String): String = (take(key) as? JsonValue.Str)?.value ?: run { failed = true; "" }

    fun bool(key: String): Boolean = (take(key) as? JsonValue.Bool)?.value ?: run { failed = true; false }

    /** A non-negative integer without fraction or exponent that fits a Long. */
    fun u64(key: String): Long {
        val t = (take(key) as? JsonValue.Num)?.text
        val n = t?.takeIf { it.all { c -> c in '0'..'9' } }?.toLongOrNull()
        if (n == null) { failed = true; return 0 }
        return n
    }

    fun array(key: String): List<JsonValue> = (take(key) as? JsonValue.Arr)?.items ?: run { failed = true; emptyList() }

    /** The object at `key`; null for JSON null (allowed) and for anything else (which fails). A missing key fails. */
    fun optObject(key: String): JsonFields? = when (val v = take(key)) {
        is JsonValue.Obj -> JsonFields(v.fields).also { if (v.duplicate) it.fail() }
        JsonValue.Null -> null
        else -> { failed = true; null }
    }

    fun denyUnknown() { if (!read.containsAll(fields.keys)) failed = true }

    companion object {
        fun of(v: JsonValue): JsonFields? = (v as? JsonValue.Obj)?.takeIf { !it.duplicate }?.let { JsonFields(it.fields) }

        /** The top-level object of `body`, null when it is not exactly one JSON object. */
        fun parse(body: String): JsonFields? = try { of(StrictJson.parse(body)) } catch (_: JsonException) { null }
    }
}
