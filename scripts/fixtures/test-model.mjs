import { createServer } from 'node:http'
import { writeFile } from 'node:fs/promises'

const richPrompt = '官方前端复刻验收'
const richCall = {
  readme: 'toolu_rich_readme',
  note: 'toolu_rich_read_note',
  write: 'toolu_rich_write_note',
  todo: 'toolu_rich_todos',
}
const finalNote = '# 发布记录\n\n版本状态：可发布\n- 核对会话输出\n- 保留真实文件差异\n'
const tasks = [
  { content: '阅读项目说明', status: 'completed' },
  { content: '更新发布记录', status: 'completed' },
  { content: '核对原生窗口', status: 'in_progress' },
]

function checkInput(schema, value, at) {
  if (schema.enum && !schema.enum.includes(value)) throw new Error(`${at} is outside the advertised enum`)
  switch (schema.type) {
    case 'object':
      for (const key of schema.required ?? []) {
        if (!Object.hasOwn(value, key)) throw new Error(`${at}.${key} is required`)
      }
      for (const [key, child] of Object.entries(value)) {
        const property = schema.properties?.[key]
        if (!property) throw new Error(`${at}.${key} is absent from the installed tool schema`)
        checkInput(property, child, `${at}.${key}`)
      }
      break
    case 'array':
      if (!Array.isArray(value)) throw new Error(`${at} requires an array`)
      for (const child of value) checkInput(schema.items, child, `${at}[]`)
      break
    case 'string':
      if (typeof value !== 'string') throw new Error(`${at} requires a string`)
      break
    default:
      throw new Error(`${at} has unsupported fixture schema type ${schema.type}`)
  }
}

function richResponse(payload, emit, finish) {
  const message = payload.messages?.at(-1)
  if (message?.role !== 'user') return false
  const content = typeof message.content === 'string' ? [{ type: 'text', text: message.content }] : message.content ?? []
  const result = content.find(block => block.type === 'tool_result' && Object.values(richCall).includes(block.tool_use_id))
  const isPrompt = content.some(block => block.type === 'text' && block.text.trimStart().startsWith(richPrompt))
  // The installed SDK quotes the user prompt in a separate, tool-less title request.
  const isTitle = !payload.tools?.length && content.some(block => block.type === 'text' &&
    block.text.startsWith('Generate the session title from this JSON array of human messages:\n') && block.text.includes(richPrompt))
  if (!result && !isPrompt && !isTitle) return false

  let nextIndex = 0
  function block(contentBlock, ...deltas) {
    const index = nextIndex++
    emit('content_block_start', { index, content_block: contentBlock })
    for (const delta of deltas) emit('content_block_delta', { index, delta })
    emit('content_block_stop', { index })
  }
  function text(value) {
    block({ type: 'text', text: '' }, { type: 'text_delta', text: value })
  }
  function thinking(value) {
    block({ type: 'thinking', thinking: '', signature: '' },
      { type: 'thinking_delta', thinking: value },
      { type: 'signature_delta', signature: 'Zml4dHVyZQ==' })
  }
  function call(id, name, input) {
    const tool = payload.tools?.find(candidate => candidate.name === name)
    if (!tool?.input_schema) throw new Error(`installed runtime did not advertise ${name}`)
    checkInput(tool.input_schema, input, name)
    block({ type: 'tool_use', id, name: tool.name, input: {} },
      { type: 'input_json_delta', partial_json: JSON.stringify(input) })
    finish('tool_use', false)
  }

  try {
    if (isTitle) {
      text('发布记录验收')
      finish('end_turn', false)
      return true
    }
    if (!result) {
      thinking('先核对项目说明和原始发布记录。\n\n只改发布记录，保持项目说明原样。')
      text('我先读取项目说明和发布记录，再更新文件。')
      call(richCall.readme, 'read', { file_path: 'README.md' })
      return true
    }
    const resultText = typeof result.content === 'string' ? result.content : result.content?.map(block => block.text ?? '').join('') ?? ''
    if (result.is_error) throw new Error(`${result.tool_use_id} failed: ${resultText}`)
    switch (result.tool_use_id) {
      case richCall.readme:
        if (!resultText.includes('release-note.md')) throw new Error('read did not return the seeded README')
        call(richCall.note, 'read', { file_path: 'release-note.md' })
        break
      case richCall.note:
        if (!resultText.includes('版本状态：草稿')) throw new Error('read did not return the original note')
        call(richCall.write, 'write', { file_path: 'release-note.md', content: finalNote })
        break
      case richCall.write:
        if (!resultText.includes('Updated file')) throw new Error('write did not report an update')
        call(richCall.todo, 'todo_write', { todos: tasks })
        break
      case richCall.todo:
        if (!resultText.includes('Updated todo list')) throw new Error('todo_write did not commit the task list')
        text([
          '**发布记录已更新**。详情见 [release-note.md](release-note.md)。',
          '',
          '| 检查项 | 结果 |',
          '| :--- | :--- |',
          '| 文件写入 | 版本状态：可发布 |',
          '| 任务进度 | 2 项完成，1 项进行中 |',
          '',
          '```text',
          'release-note.md',
          'release_ready = true',
          '```',
          '',
          '![发布状态标记](release-status.svg)',
        ].join('\n'))
        finish('end_turn', false)
        break
    }
  } catch (error) {
    console.error(`Rich desktop fixture: ${error.message}`)
    text(`验收 fixture 失败：${error.message}`)
    finish('end_turn', false)
  }
  return true
}

const portFile = process.argv[2]
if (!portFile) throw new Error('Expected a path for the selected test port')

const server = createServer(async (req, res) => {
  if (req.url !== '/v1/messages' || req.method !== 'POST') {
    res.writeHead(404).end()
    return
  }
  let payload
  try {
    const chunks = []
    for await (const chunk of req) chunks.push(chunk)
    payload = JSON.parse(Buffer.concat(chunks))
  } catch {
    res.writeHead(400).end()
    return
  }
  res.writeHead(200, { 'Content-Type': 'text/event-stream', 'Cache-Control': 'no-cache' })
  const emit = (type, fields = {}) => res.write(`event: ${type}\ndata: ${JSON.stringify({ type, ...fields })}\n\n`)
  emit('message_start', { message: { id: 'msg_local_check', type: 'message', role: 'assistant', model: payload.model, content: [], stop_reason: null, stop_sequence: null, usage: { input_tokens: 25, output_tokens: 0 } } })
  const last = JSON.stringify(payload.messages?.at(-1) ?? {})
  const finish = (reason, closeBlock = true) => {
    if (closeBlock) emit('content_block_stop', { index: 0 })
    emit('message_delta', { delta: { stop_reason: reason, stop_sequence: null }, usage: { output_tokens: 40 } })
    emit('message_stop')
    res.end()
  }
  if (richResponse(payload, emit, finish)) return
  if (last.includes('请问我选择')) {
    if (!payload.tools?.some(tool => tool.name === 'ask_user_question')) {
      emit('content_block_start', { index: 0, content_block: { type: 'text', text: '缺少提问工具。' } })
      finish('end_turn')
      return
    }
    const input = { questions: [{ id: 'next', question: '接下来先做哪项？', options: [{ label: '核对目标' }, { label: '整理目录' }] }] }
    emit('content_block_start', { index: 0, content_block: { type: 'tool_use', id: 'toolu_local_question', name: 'ask_user_question', input: {} } })
    emit('content_block_delta', { index: 0, delta: { type: 'input_json_delta', partial_json: JSON.stringify(input) } })
    finish('tool_use')
    return
  }
  if (last.includes('toolu_local_question') && last.includes('tool_result')) {
    emit('content_block_start', { index: 0, content_block: { type: 'text', text: '' } })
    emit('content_block_delta', { index: 0, delta: { type: 'text_delta', text: last.includes('核对目标') ? '已收到选择：核对目标。' : '没有收到正确的选择。' } })
    finish('end_turn')
    return
  }
  // A longer hold lets the native QueueDock acceptance edit and remove a
  // queued turn before the current turn completes.
  const queueDockHold = last.includes('队列 Dock 验收保持运行') && (payload.tools?.length ?? 0) > 0
  const hold = last.includes('请保持运行') || queueDockHold
  emit('content_block_start', { index: 0, content_block: { type: 'text', text: '' } })
  emit('content_block_delta', { index: 0, delta: { type: 'text_delta', text: hold ? '项目尚未完成，测试正在运行。' : '我看到了这个项目。\n\n' } })
  const timer = setTimeout(() => {
    emit('content_block_delta', { index: 0, delta: { type: 'text_delta', text: '这段回复来自本机测试模型。会话由 DSH 保存。' } })
    finish('end_turn')
  }, queueDockHold ? 90_000 : hold ? 45_000 : 750)
  res.on('close', () => clearTimeout(timer))
})

server.listen(0, '127.0.0.1', async () => {
  await writeFile(portFile, String(server.address().port))
})
