// args.ts — 参数输入字符串与 argv 数组互转（引号感知）
//
// 后端通过 exec.Command 把 args 作为独立 argv 传给系统，不经过 shell。
// 因此前端输入框需要把用户输入的字符串拆成 argv 数组：
//   - 空格/Tab 分隔 token
//   - 双引号或单引号包裹的段落内，空格与制表符保持字面含义
//   - 双引号内可用 \" 表示字面双引号
//   - 与 shell 一致，紧邻引号的段落会拼进同一个 token（如 -p"含 空格"）
//
// 例: -p "D:\Program Files\server\nginx"  =>  ['-p', 'D:\Program Files\server\nginx']

export function parseArgs(input: string): string[] {
  const tokens: string[] = []
  let cur = ''
  let hasToken = false
  let quote: '"' | "'" | '' = ''
  for (let i = 0; i < input.length; i++) {
    const ch = input[i]
    if (quote) {
      if (ch === '\\' && quote === '"' && i + 1 < input.length && input[i + 1] === '"') {
        cur += '"'
        i++
        hasToken = true
        continue
      }
      if (ch === quote) {
        quote = ''
        continue
      }
      cur += ch
      hasToken = true
      continue
    }
    if (ch === '"' || ch === "'") {
      quote = ch
      hasToken = true
      continue
    }
    if (ch === ' ' || ch === '\t') {
      if (hasToken) {
        tokens.push(cur)
        cur = ''
        hasToken = false
      }
      continue
    }
    cur += ch
    hasToken = true
  }
  if (hasToken || cur) tokens.push(cur)
  return tokens.filter((t) => t.length > 0)
}

// token 里含空白或引号时，回填输入框需要重新加引号（编辑态 round-trip 不丢空格）
function needsQuote(token: string): boolean {
  return token === '' || /[\s"']/.test(token)
}

export function formatArgs(args: string[]): string {
  return args
    .map((a) => (needsQuote(a) ? `"${a.replace(/"/g, '\\"')}"` : a))
    .join(' ')
}
