package org.gala.ide.intellij

import com.intellij.lang.annotation.AnnotationHolder
import com.intellij.lang.annotation.Annotator
import com.intellij.lang.annotation.HighlightSeverity
import com.intellij.openapi.editor.DefaultLanguageHighlighterColors
import com.intellij.openapi.editor.colors.TextAttributesKey
import com.intellij.psi.PsiElement
import org.antlr.intellij.adaptor.lexer.TokenIElementType
import org.gala.ide.intellij.parser.galaLexer
import org.gala.ide.intellij.psi.*

/**
 * Semantic annotator for GALA — provides highlighting beyond lexer-level tokens.
 *
 * Highlights:
 * - Built-in type names (int, string, bool, etc.) as class/type color
 * - true/false/nil as keyword color
 * - Unresolved references with weak warning
 * - String interpolation variables inside s"..." and f"..."
 */
class GalaAnnotator : Annotator {

    companion object {
        val BUILTIN_TYPE = TextAttributesKey.createTextAttributesKey(
            "GALA_BUILTIN_TYPE", DefaultLanguageHighlighterColors.CLASS_NAME
        )
        val FUNCTION_CALL = TextAttributesKey.createTextAttributesKey(
            "GALA_FUNCTION_CALL", DefaultLanguageHighlighterColors.FUNCTION_CALL
        )
        val FUNCTION_DECLARATION = TextAttributesKey.createTextAttributesKey(
            "GALA_FUNCTION_DECLARATION", DefaultLanguageHighlighterColors.FUNCTION_DECLARATION
        )
        val PARAMETER = TextAttributesKey.createTextAttributesKey(
            "GALA_PARAMETER", DefaultLanguageHighlighterColors.PARAMETER
        )
        val LOCAL_VARIABLE = TextAttributesKey.createTextAttributesKey(
            "GALA_LOCAL_VARIABLE", DefaultLanguageHighlighterColors.LOCAL_VARIABLE
        )
        val TYPE_PARAMETER = TextAttributesKey.createTextAttributesKey(
            "GALA_TYPE_PARAMETER", DefaultLanguageHighlighterColors.CLASS_NAME
        )
        // Fallback to INSTANCE_FIELD: its foreground is explicitly set in
        // the stock Default/Darcula schemes (purple, italic), so it
        // overrides the lexer's STRING green even when no bundled GALA
        // color scheme is active. TEMPLATE_LANGUAGE_COLOR only tints the
        // background — STRING's foreground leaks through, making ${...}
        // visually indistinguishable from the surrounding string. The
        // bundled colorSchemes/*.xml set explicit foreground on top of
        // this fallback.
        val INTERPOLATION_VAR = TextAttributesKey.createTextAttributesKey(
            "GALA_INTERPOLATION_VAR", DefaultLanguageHighlighterColors.INSTANCE_FIELD
        )

        private val BUILTIN_TYPE_NAMES = setOf(
            "any", "bool", "byte", "rune", "error",
            "int", "int8", "int16", "int32", "int64",
            "uint", "uint8", "uint16", "uint32", "uint64", "uintptr",
            "float32", "float64",
            "complex64", "complex128",
            "string"
        )

        // Built-in functions available without import. Keep in sync with the
        // LSP server's builtinFuncs in internal/lsp/completion.go.
        //
        // The bare Go builtins (len/append/make/new/cap/copy/delete/close/
        // complex/real/imag/panic/recover/min/max/clear) are deliberately NOT here: they are
        // forbidden on GALA's surface (GALA-E0035, see
        // forbiddenGoBuiltinSuggestions in
        // internal/transpiler/transformer/calls.go), so highlighting them as
        // available builtins would contradict the compiler. Use `.Size()` /
        // `.ByteSize()` or the go_interop wrappers instead.
        private val BUILTIN_FUNCTION_NAMES = setOf(
            "Println", "Print",
            "SliceOf",
            // Auto-imported std prelude constructors / converters (distinctive
            // names — see internal/transpiler/registry/std.go and std/*.gala)
            "NewImmutable", "NewEmbeddedFS",
            "FromError", "FromOption", "FromEitherError",
            "PanicStack"
        )

        // Standard library types (auto-imported / prelude — available without
        // an explicit import). Source of truth: exported types in `package std`
        // (std/*.gala) plus the prelude list in
        // internal/transpiler/registry/std.go.
        private val STD_TYPE_NAMES = setOf(
            // Core sealed types and their constructors
            "Option", "Some", "None",
            "Either", "Left", "Right",
            "Try", "Success", "Failure",
            // Fundamental value types
            "Immutable", "Void", "EmbeddedFS",
            // Pointers: the non-null marker and the pointer that may be absent
            "Ptr", "OptionPtr",
            // Tuple family (Tuple is the 2-tuple, Tuple3+ are higher arities)
            "Tuple", "Tuple3", "Tuple4", "Tuple5", "Tuple6",
            "Tuple7", "Tuple8", "Tuple9", "Tuple10",
            // Traits / interfaces
            "Traversable", "Iterable", "Seq", "Hashable", "Ordered",
            // Errors and reflection-free metadata (JSON codec)
            "NoSuchElementError", "StructMeta", "ValueMeta", "FieldEncoder", "FieldDecoder"
        )
    }

    override fun annotate(element: PsiElement, holder: AnnotationHolder) {
        val elementType = element.node?.elementType ?: return

        // Check leaf tokens
        if (elementType is TokenIElementType) {
            when (elementType.antlrTokenType) {
                galaLexer.IDENTIFIER -> annotateIdentifier(element, holder)
                galaLexer.INTERPOLATED_STRING, galaLexer.FORMAT_STRING -> annotateInterpolatedString(element, holder)
            }
            return
        }

        // Also check children of composite nodes for interpolated strings
        // (the annotator may be called on the wrapper node, not the token)
        for (child in element.children) {
            val childType = child.node?.elementType
            if (childType is TokenIElementType) {
                when (childType.antlrTokenType) {
                    galaLexer.INTERPOLATED_STRING, galaLexer.FORMAT_STRING -> annotateInterpolatedString(child, holder)
                }
            }
        }
    }

    private fun annotateIdentifier(element: PsiElement, holder: AnnotationHolder) {
        val text = element.text

        // Built-in types get class name highlighting
        if (text in BUILTIN_TYPE_NAMES) {
            holder.newSilentAnnotation(HighlightSeverity.INFORMATION)
                .textAttributes(BUILTIN_TYPE)
                .create()
            return
        }

        // Standard library types get class name highlighting
        if (text in STD_TYPE_NAMES) {
            holder.newSilentAnnotation(HighlightSeverity.INFORMATION)
                .textAttributes(BUILTIN_TYPE)
                .create()
            return
        }

        // Built-in functions get function call highlighting
        if (text in BUILTIN_FUNCTION_NAMES) {
            holder.newSilentAnnotation(HighlightSeverity.INFORMATION)
                .textAttributes(FUNCTION_CALL)
                .create()
            return
        }

        // Check the PSI context to determine the kind of identifier
        val parent = element.parent ?: return

        // Function declaration name
        if (parent is IdentifierNode) {
            val grandparent = parent.parent
            if (grandparent is FunctionDeclarationNode && grandparent.nameIdentifier === parent) {
                holder.newSilentAnnotation(HighlightSeverity.INFORMATION)
                    .textAttributes(FUNCTION_DECLARATION)
                    .create()
                return
            }
        }

        // Any identifier sitting inside a type context (parameter type, return
        // type, struct field type, generic arg, type alias RHS, etc.) gets the
        // class-name color. This catches user-defined types like Request or
        // Handler without requiring them in a hardcoded set.
        if (isInsideTypeContext(element)) {
            holder.newSilentAnnotation(HighlightSeverity.INFORMATION)
                .textAttributes(BUILTIN_TYPE)
                .create()
            return
        }
    }

    private fun isInsideTypeContext(element: PsiElement): Boolean {
        var node = element.parent
        var depth = 0
        while (node != null && depth < 8) {
            if (node.node?.elementType === GalaTokenTypes.RULE_TYPE) {
                return true
            }
            node = node.parent
            depth++
        }
        return false
    }

    private fun annotateInterpolatedString(element: PsiElement, holder: AnnotationHolder) {
        // Highlight $variable and ${expression} inside interpolated strings
        val text = element.text
        val startOffset = element.textRange.startOffset
        var i = 0

        while (i < text.length) {
            // Skip an escape (read in pairs, as the lexer does, so `\\$x`
            // still interpolates) and an escaped dollar ($$)
            if (text[i] == '\\' || (text[i] == '$' && i + 1 < text.length && text[i + 1] == '$')) {
                i += 2
                continue
            }
            if (text[i] == '$' && i + 1 < text.length) {
                if (text[i + 1] == '{') {
                    // ${expression} — highlight the ${ and }. Walk it as the
                    // lexer's BRACE_CONTENT does (and interpolation.EndOfEmbeddedExpr):
                    // a `\` escapes the next character, and a "string literal" (or
                    // \"string\" in the escaped-quote form), a 'rune literal' and a
                    // `raw string` are opaque, so a brace in one neither nests nor
                    // closes.
                    val braceStart = i
                    var depth = 1
                    var j = i + 2
                    while (j < text.length && depth > 0) {
                        when (text[j]) {
                            '\\' -> j = if (j + 1 < text.length && text[j + 1] == '"') endOfEscapedString(text, j) else j + 1
                            '"' -> {
                                j++
                                while (j < text.length && text[j] != '"') {
                                    if (text[j] == '\\') j++
                                    j++
                                }
                            }
                            '\'' -> j = endOfRuneLiteral(text, j)
                            '`' -> text.indexOf('`', j + 1).let { j = if (it < 0) text.length else it }
                            '{' -> depth++
                            '}' -> depth--
                        }
                        j++
                    }
                    if (depth == 0) {
                        holder.newSilentAnnotation(HighlightSeverity.INFORMATION)
                            .range(com.intellij.openapi.util.TextRange(startOffset + braceStart, startOffset + j))
                            .textAttributes(INTERPOLATION_VAR)
                            .create()
                        i = j
                        continue
                    }
                } else if (text[i + 1].isLetter() || text[i + 1] == '_') {
                    // $variable — highlight $var
                    val varStart = i
                    var j = i + 1
                    while (j < text.length && (text[j].isLetterOrDigit() || text[j] == '_')) {
                        j++
                    }
                    holder.newSilentAnnotation(HighlightSeverity.INFORMATION)
                        .range(com.intellij.openapi.util.TextRange(startOffset + varStart, startOffset + j))
                        .textAttributes(INTERPOLATION_VAR)
                        .create()
                    i = j
                    continue
                }
            }
            i++
        }
    }

    // The index of the `"` of the `\"` closing the escaped-quote string whose
    // `\"` opens at text[open], or text.length when it is unterminated (a
    // "string" in it is skipped whole): interpolation.endOfEscapedString.
    private fun endOfEscapedString(text: String, open: Int): Int {
        var j = open + 2
        while (j < text.length) {
            if (text[j] == '"') {
                // a "string" inside it is skipped whole
                j++
                while (j < text.length && text[j] != '"') {
                    if (text[j] == '\\') j++
                    j++
                }
            } else if (text[j] == '\\' && j + 1 < text.length) {
                if (text[j + 1] == '"') return j + 1
                j++
            }
            j++
        }
        return text.length
    }

    // The index of the `'` closing the rune literal that opens at text[open] (one
    // character, or a `\` and the character it escapes), or open when the
    // apostrophe opens none: interpolation.endOfRuneLiteral, over UTF-16.
    private fun endOfRuneLiteral(text: String, open: Int): Int {
        var i = open + 1
        if (i >= text.length || text[i] == '\'' || text[i] == '\r' || text[i] == '\n') return open
        if (text[i] == '\\') i++
        if (i >= text.length) return open
        val end = i + Character.charCount(text.codePointAt(i))
        return if (end < text.length && text[end] == '\'') end else open
    }
}
