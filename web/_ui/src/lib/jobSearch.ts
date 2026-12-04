export function parseTerms(query: string): readonly string[] {
  return query.trim().toLowerCase().split(/\s+/).filter(Boolean);
}

/** Subsequence match: every character of `term` appears in `haystack`, in order. */
export function fuzzyMatch(haystack: string, term: string): boolean {
  let i = 0;
  for (let h = 0; h < haystack.length && i < term.length; h++) {
    if (haystack[h] === term[i]) i++;
  }
  return i === term.length;
}
