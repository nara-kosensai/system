/**
 * 様式の条件（if/then/else・allOf・not など）を、値に当てはめて合うかを見る小さな検査。
 * 画面で「今効いている項目と必須」を決めるためだけに使う。提出の検証はサーバーが行う。
 * 正規表現（pattern）は見ない（サーバーに任せる。画面で正規表現を動かさない）。
 * 未知のキーワードは無視する（合わないものとして扱わない）。
 */
export type Schema = boolean | Record<string, unknown>;

const isObj = (v: unknown): v is Record<string, unknown> =>
  typeof v === 'object' && v !== null && !Array.isArray(v);

export function typeOf(v: unknown): string {
  if (v === null) return 'null';
  if (Array.isArray(v)) return 'array';
  if (typeof v === 'number') return Number.isInteger(v) ? 'integer' : 'number';
  return typeof v; // string / boolean / object / undefined
}

export function deepEqual(a: unknown, b: unknown): boolean {
  if (a === b) return true;
  if (Array.isArray(a) && Array.isArray(b)) {
    return a.length === b.length && a.every((x, i) => deepEqual(x, b[i]));
  }
  if (isObj(a) && isObj(b)) {
    const ka = Object.keys(a);
    return (
      ka.length === Object.keys(b).length &&
      ka.every((k) => Object.hasOwn(b, k) && deepEqual(a[k], b[k]))
    );
  }
  return false;
}

const typeMatches = (want: string, v: unknown): boolean => {
  const got = typeOf(v);
  if (want === 'number') return got === 'number' || got === 'integer';
  return got === want;
};

/** 値が schema に合うか。undefined の値は「無い」として扱う（properties は値がある項目だけ見る） */
export function matches(schema: Schema, value: unknown): boolean {
  if (typeof schema === 'boolean') return schema;
  if (!isObj(schema)) return true;

  if ('type' in schema) {
    const t = schema.type;
    const list = Array.isArray(t) ? t : [t];
    if (!list.some((w) => typeof w === 'string' && typeMatches(w, value))) return false;
  }
  if ('const' in schema && !deepEqual(schema.const, value)) return false;
  if (Array.isArray(schema.enum) && !schema.enum.some((e) => deepEqual(e, value))) return false;

  if (typeof value === 'number') {
    if (typeof schema.minimum === 'number' && value < schema.minimum) return false;
    if (typeof schema.maximum === 'number' && value > schema.maximum) return false;
  }
  if (typeof value === 'string') {
    const len = [...value].length;
    if (typeof schema.minLength === 'number' && len < schema.minLength) return false;
    if (typeof schema.maxLength === 'number' && len > schema.maxLength) return false;
  }
  if (Array.isArray(value)) {
    if (typeof schema.minItems === 'number' && value.length < schema.minItems) return false;
    if (typeof schema.maxItems === 'number' && value.length > schema.maxItems) return false;
    if (schema.uniqueItems === true) {
      for (let i = 0; i < value.length; i++)
        for (let j = i + 1; j < value.length; j++) if (deepEqual(value[i], value[j])) return false;
    }
    if (schema.items !== undefined && !value.every((x) => matches(schema.items as Schema, x)))
      return false;
  }
  if (isObj(value)) {
    if (
      Array.isArray(schema.required) &&
      !schema.required.every((k) => value[k as string] !== undefined)
    )
      return false;
    if (isObj(schema.properties)) {
      for (const k of Object.keys(schema.properties)) {
        if (value[k] === undefined) continue;
        if (!matches(schema.properties[k] as Schema, value[k])) return false;
      }
    }
  }

  if (Array.isArray(schema.allOf) && !schema.allOf.every((s) => matches(s as Schema, value)))
    return false;
  if (Array.isArray(schema.anyOf) && !schema.anyOf.some((s) => matches(s as Schema, value)))
    return false;
  if (
    Array.isArray(schema.oneOf) &&
    schema.oneOf.filter((s) => matches(s as Schema, value)).length !== 1
  )
    return false;
  if (schema.not !== undefined && matches(schema.not as Schema, value)) return false;

  if (schema.if !== undefined) {
    const branch = matches(schema.if as Schema, value) ? schema.then : schema.else;
    if (branch !== undefined && !matches(branch as Schema, value)) return false;
  }
  return true;
}
