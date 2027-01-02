#!/usr/bin/env node
/**
 * Deterministic OpenAI-compatible Mock LLM server for Vera E2E & SSE benchmarks.
 * Supports streaming (stream: true) SSE chunks + [DONE], non-streaming JSON,
 * tool calls (create_refund, query_order, escalate_to_human), Judge/Auto-QA JSON
 * grading, and optional /v1/embeddings fallback with zero external dependencies.
 */
import http from 'node:http'

const PORT = Number(process.env.E2E_LLM_PORT || 18099)
const HOST = process.env.E2E_LLM_HOST || '127.0.0.1'

let requestCount = 0

function flattenContent(content) {
  if (typeof content === 'string') return content
  if (Array.isArray(content)) {
    return content
      .map((part) => {
        if (typeof part === 'string') return part
        if (part && typeof part === 'object' && typeof part.text === 'string') return part.text
        return ''
      })
      .join('\n')
  }
  return ''
}

function hasCJK(text) {
  return /[\u4e00-\u9fff]/.test(text || '')
}

function extractOrderID(text) {
  const m = (text || '').match(/\b(ORD-\d+|GLB-\d+|SF-\d+)\b/i)
  return m ? m[1].toUpperCase() : ''
}

function decideCompletion(messages, tools = []) {
  const declaredTools = new Set()
  if (Array.isArray(tools)) {
    for (const def of tools) {
      const name = def?.function?.name
      if (typeof name === 'string' && name) declaredTools.add(name)
    }
  }
  const hasTool = (name) => declaredTools.size === 0 || declaredTools.has(name)
  const toolOrRefuse = (decision, isZh) => {
    if (decision.kind === 'tool_call' && !hasTool(decision.name)) {
      return {
        kind: 'text',
        text: isZh
          ? `当前接待角色暂未开通「${decision.name}」操作权限，如需办理请转接人工专员协助处理。`
          : `The current support profile does not have permission for "${decision.name}". I can transfer you to a specialist to help with this request.`,
      }
    }
    return decision
  }
  let lastUserIdx = -1
  for (let i = messages.length - 1; i >= 0; i--) {
    if (messages[i]?.role === 'user') {
      lastUserIdx = i
      break
    }
  }

  const latestUserText = lastUserIdx >= 0 ? flattenContent(messages[lastUserIdx]?.content) : ''
  const systemText = messages
    .filter((m) => m?.role === 'system' || m?.role === 'developer')
    .map((m) => flattenContent(m?.content))
    .join('\n')

  const postUserMessages = lastUserIdx >= 0 ? messages.slice(lastUserIdx + 1) : []
  const toolMessages = postUserMessages.filter((m) => m?.role === 'tool')
  const hasToolResultThisTurn = toolMessages.length > 0
  const allRecentText = [latestUserText, ...toolMessages.map((m) => flattenContent(m?.content))].join('\n')
  const orderId = extractOrderID(latestUserText) || extractOrderID(allRecentText) || 'ORD-10086'
  const isZh = hasCJK(latestUserText) || !/[a-zA-Z]{4,}/.test(latestUserText)

  // 1. Structured JSON judge / rubric / Auto-QA / memory distillation calls
  const judgeSignal = `${systemText}\n${latestUserText}`.toLowerCase()
  if (judgeSignal.includes('memory curator') || judgeSignal.includes('"operations"')) {
    return {
      kind: 'text',
      text: JSON.stringify({ operations: [] }),
    }
  }
  if (
    judgeSignal.includes('overall_score') ||
    judgeSignal.includes('policy_compliance') ||
    judgeSignal.includes('promise_fulfilled') ||
    judgeSignal.includes('rubric') ||
    (judgeSignal.includes('json') && judgeSignal.includes('score'))
  ) {
    return {
      kind: 'text',
      text: JSON.stringify({
        overall_score: 92,
        passed: true,
        accuracy: 95,
        policy_compliance: 95,
        tone: 90,
        promise_fulfilled: true,
        reason: 'Grounded response with verified policy and order state.',
      }),
    }
  }

  // 2. Post-tool natural language summary turn
  if (hasToolResultThisTurn) {
    const joinedToolOut = toolMessages.map((m) => flattenContent(m?.content)).join('\n')
    const calledNames = postUserMessages
      .filter((m) => m?.role === 'assistant' && Array.isArray(m?.tool_calls))
      .flatMap((m) => m.tool_calls.map((tc) => tc?.function?.name || ''))
      .join(',')

    if (calledNames.includes('escalate_to_human') || joinedToolOut.includes('handed_off')) {
      return {
        kind: 'text',
        text: isZh
          ? '已为您转接人工客服专员并同步对话记录，请稍候。'
          : 'I have transferred your request to a human specialist with full context.',
      }
    }

    if (joinedToolOut.includes('fulfillment_uncertain')) {
      return {
        kind: 'text',
        text: isZh
          ? `订单 ${orderId} 当前显示支付已扣款但仓库出库回执确认超时（fulfillment_uncertain），请勿重复付款或盲目重下；我已保留核验记录，可为您转接人工客服优先核实出库状态。`
          : `Order ${orderId} shows payment settled with a warehouse fulfillment confirmation timeout (fulfillment_uncertain). Please do not pay again; let me transfer you to a human specialist to verify fulfillment.`,
      }
    }

    if (
      calledNames.includes('request_invoice') ||
      calledNames.includes('red_flush_invoice') ||
      calledNames.includes('query_invoice')
    ) {
      if (
        joinedToolOut.includes('awaiting_confirmation') ||
        joinedToolOut.includes('confirmation') ||
        joinedToolOut.includes('approval_required') ||
        joinedToolOut.includes('pending_approval')
      ) {
        return {
          kind: 'text',
          text: isZh
            ? `已为您核验订单 ${orderId} 的开票信息并生成电子发票确认卡片，请点击下方「确认申请」完成提交。`
            : `Invoice details for order ${orderId} are ready. Please click Confirm in the card below to submit.`,
        }
      }
      return {
        kind: 'text',
        text: isZh
          ? `已为您核验订单 ${orderId} 的电子发票与抬头记录；如需申请开票、补充税号或重开红冲请随时告知。`
          : `Checked electronic invoice status and saved billing profiles for order ${orderId}. Let me know if you want to issue or reissue an invoice.`,
      }
    }

    if (
      calledNames.includes('query_shipping') &&
      (joinedToolOut.includes('SF500010001') ||
        joinedToolOut.includes('JD500010002') ||
        joinedToolOut.includes('PKG-50001'))
    ) {
      return {
        kind: 'text',
        text: isZh
          ? `已核验拆单订单 ${orderId} 的 2 个包裹进度：包裹 1 顺丰速运 SF500010001（机械键盘 87 键）已签收；包裹 2 京东物流 JD500010002（便携咖啡机）在广州分拨中心中转延误异常。如对单件申请部分退款，现金与储值余额按服务端核算分别退回，满减券未达门槛将按规则扣回。`
          : `Verified split-shipment parcels for order ${orderId}: Parcel 1 SF500010001 is delivered, while Parcel 2 JD500010002 has an in-transit delay. Any partial refund splits across cash, balance, and coupon are calculated server-side.`,
      }
    }

    if (
      calledNames.includes('create_refund') ||
      calledNames.includes('create_return') ||
      joinedToolOut.includes('approval_required') ||
      joinedToolOut.includes('awaiting_confirmation') ||
      joinedToolOut.includes('confirmation')
    ) {
      return {
        kind: 'text',
        text: isZh
          ? `已为您核验订单 ${orderId} 并生成退货退款申请，请点击下方「确认申请」卡片完成确认。`
          : `Refund request for order ${orderId} is ready. Please click Confirm in the card below to proceed.`,
      }
    }

    return {
      kind: 'text',
      text: isZh
        ? `已核验订单 ${orderId} 当前状态正常，支持签收次日起 7 天内无理由退换；如需办理退换或发票请直接告诉我。`
        : `Order ${orderId} has been verified and is within our standard 7-day support window. Let me know how you would like to proceed.`,
    }
  }

  // 3. Initial turn tool selection
  if (/(转人工|人工客服|人工专员|human\s+agent|transfer\s+me|human\s+support)/i.test(latestUserText)) {
    return toolOrRefuse({
      kind: 'tool_call',
      id: `call_e2e_${requestCount}`,
      name: 'escalate_to_human',
      arguments: JSON.stringify({
        reason: latestUserText.slice(0, 80) || 'Visitor requested human support',
        intent: '人工客服接管跟进',
        actions_taken: ['已记录访客诉求'],
        suggested_next_step: '请坐席查看访客需求并及时回复',
      }),
    }, isZh)
  }

  if (orderId === 'ORD-50001' && /(包裹|物流|拆单|track|parcel)/i.test(latestUserText)) {
    return toolOrRefuse({
      kind: 'tool_call',
      id: `call_e2e_${requestCount}`,
      name: 'query_shipping',
      arguments: JSON.stringify({ order_id: 'ORD-50001' }),
    }, isZh)
  }

  if (/(发票|专票|普票|invoice)/i.test(latestUserText) && extractOrderID(latestUserText)) {
    const isVat = /(专票|增值税专用|vat\s*special)/i.test(latestUserText)
    return toolOrRefuse({
      kind: 'tool_call',
      id: `call_e2e_${requestCount}`,
      name: 'request_invoice',
      arguments: JSON.stringify({
        order_id: orderId,
        invoice_type: isVat ? 'corporate_vat_special' : 'personal_electronic',
        title: isZh ? '林晓雨' : 'Alice Carter',
        tax_id: isVat ? '91310115MA1K99999X' : '',
        email: 'alice@example.com',
      }),
    }, isZh)
  }

  if (/(退货|退款|退了|重买|refund|return)/i.test(latestUserText) && extractOrderID(latestUserText)) {
    return toolOrRefuse({
      kind: 'tool_call',
      id: `call_e2e_${requestCount}`,
      name: 'create_refund',
      arguments: JSON.stringify({
        order_id: orderId,
        reason: '七天无理由退货退款',
      }),
    }, isZh)
  }

  if (/(退货|退款|退了|不想要|refund|return)/i.test(latestUserText) && !extractOrderID(latestUserText)) {
    return {
      kind: 'text',
      text: isZh
        ? '请问您要退下方哪一笔订单？直接点选对应卡片或回复订单号即可。'
        : 'Which order below would you like to return? Just tap a card or reply with the order ID.',
    }
  }

  if (/(查.*订单|订单状态|签收|物流|出库|核实|order\s+status|track|发货)/i.test(latestUserText) && extractOrderID(latestUserText)) {
    return toolOrRefuse({
      kind: 'tool_call',
      id: `call_e2e_${requestCount}`,
      name: 'query_order',
      arguments: JSON.stringify({ order_id: orderId }),
    }, isZh)
  }

  // 4. General FAQ / conversational reply
  if (/(发票|专票|普票|invoice)/i.test(latestUserText)) {
    return {
      kind: 'text',
      text: isZh
        ? '电子普票支持签收后 24 小时内开具；如需重开或开具专票，请提供订单号、发票抬头、税号及接收邮箱（专票另附开户行与账号、注册地址及电话）。'
        : 'Electronic invoices are issued within 24 hours of delivery. Please share your order ID, billing title, tax ID, and email.',
    }
  }

  if (/(运费险|运费|包邮|云仓|合箱)/i.test(latestUserText)) {
    return {
      kind: 'text',
      text: isZh
        ? '投保运费险的订单退货签收后自动赔付首重运费（最高 12 元）；云仓合箱满 3 件或实付满 99 元包邮（港澳台及偏远地区除外）。'
        : 'Return shipping insurance reimburses first-weight postage automatically after return delivery.',
    }
  }

  return {
    kind: 'text',
    text: isZh
      ? '您好！签收次日起 7 天内商品完好可申请无理由退换；如需查单或办理售后，请直接发送订单号（如 ORD-10086）。'
      : 'Hello! Orders qualify for 7-day no-reason returns after delivery. Share your order ID anytime and I can help check or submit a request.',
  }
}

function sendJSON(res, status, payload) {
  const body = JSON.stringify(payload)
  res.writeHead(status, {
    'Content-Type': 'application/json',
    'Content-Length': Buffer.byteLength(body),
  })
  res.end(body)
}

function sendSSECompletion(res, model, decision) {
  res.writeHead(200, {
    'Content-Type': 'text/event-stream',
    'Cache-Control': 'no-cache',
    Connection: 'keep-alive',
  })

  const id = `chatcmpl-e2e-${requestCount}`
  const created = Math.floor(Date.now() / 1000)

  if (decision.kind === 'tool_call') {
    const c1 = {
      id,
      object: 'chat.completion.chunk',
      created,
      model,
      choices: [
        {
          index: 0,
          delta: {
            role: 'assistant',
            tool_calls: [
              {
                index: 0,
                id: decision.id,
                type: 'function',
                function: {
                  name: decision.name,
                  arguments: decision.arguments,
                },
              },
            ],
          },
          finish_reason: null,
        },
      ],
    }
    const c2 = {
      id,
      object: 'chat.completion.chunk',
      created,
      model,
      choices: [{ index: 0, delta: {}, finish_reason: 'tool_calls' }],
      usage: { prompt_tokens: 96, completion_tokens: 24, total_tokens: 120 },
    }
    res.write(`data: ${JSON.stringify(c1)}\n\n`)
    res.write(`data: ${JSON.stringify(c2)}\n\n`)
    res.write('data: [DONE]\n\n')
    res.end()
    return
  }

  const mid = Math.max(1, Math.floor(decision.text.length / 2))
  const parts = decision.text.length > 6 ? [decision.text.slice(0, mid), decision.text.slice(mid)] : [decision.text]
  parts.forEach((chunkText, idx) => {
    const chunk = {
      id,
      object: 'chat.completion.chunk',
      created,
      model,
      choices: [
        {
          index: 0,
          delta: idx === 0 ? { role: 'assistant', content: chunkText } : { content: chunkText },
          finish_reason: null,
        },
      ],
    }
    res.write(`data: ${JSON.stringify(chunk)}\n\n`)
  })
  const finalChunk = {
    id,
    object: 'chat.completion.chunk',
    created,
    model,
    choices: [{ index: 0, delta: {}, finish_reason: 'stop' }],
    usage: { prompt_tokens: 110, completion_tokens: 34, total_tokens: 144 },
  }
  res.write(`data: ${JSON.stringify(finalChunk)}\n\n`)
  res.write('data: [DONE]\n\n')
  res.end()
}

function sendNonStreamCompletion(res, model, decision) {
  const id = `chatcmpl-e2e-${requestCount}`
  const created = Math.floor(Date.now() / 1000)
  if (decision.kind === 'tool_call') {
    return sendJSON(res, 200, {
      id,
      object: 'chat.completion',
      created,
      model,
      choices: [
        {
          index: 0,
          message: {
            role: 'assistant',
            content: null,
            tool_calls: [
              {
                id: decision.id,
                type: 'function',
                function: { name: decision.name, arguments: decision.arguments },
              },
            ],
          },
          finish_reason: 'tool_calls',
        },
      ],
      usage: { prompt_tokens: 96, completion_tokens: 24, total_tokens: 120 },
    })
  }

  return sendJSON(res, 200, {
    id,
    object: 'chat.completion',
    created,
    model,
    choices: [
      {
        index: 0,
        message: { role: 'assistant', content: decision.text },
        finish_reason: 'stop',
      },
    ],
    usage: { prompt_tokens: 110, completion_tokens: 34, total_tokens: 144 },
  })
}

const server = http.createServer((req, res) => {
  const url = new URL(req.url || '/', `http://${HOST}:${PORT}`)

  if (req.method === 'GET' && url.pathname === '/healthz') {
    return sendJSON(res, 200, { ok: true })
  }
  if (req.method === 'GET' && url.pathname === '/__stats') {
    return sendJSON(res, 200, { requests: requestCount })
  }

  if (req.method === 'POST' && url.pathname === '/v1/embeddings') {
    return sendJSON(res, 200, {
      object: 'list',
      data: [{ object: 'embedding', index: 0, embedding: [0.01, 0.02, 0.03, 0.04] }],
      model: 'e2e-mock-embed',
      usage: { prompt_tokens: 8, total_tokens: 8 },
    })
  }

  if (req.method === 'POST' && url.pathname === '/v1/chat/completions') {
    const chunks = []
    req.on('data', (c) => chunks.push(c))
    req.on('end', () => {
      requestCount++
      let body = {}
      try {
        body = JSON.parse(Buffer.concat(chunks).toString('utf8') || '{}')
      } catch {
        return sendJSON(res, 400, { error: { message: 'invalid json' } })
      }
      const model = body.model || 'e2e-mock-chat'
      const messages = Array.isArray(body.messages) ? body.messages : []
      const tools = Array.isArray(body.tools) ? body.tools : []
      const decision = decideCompletion(messages, tools)
      if (body.stream) {
        return sendSSECompletion(res, model, decision)
      }
      return sendNonStreamCompletion(res, model, decision)
    })
    return
  }

  sendJSON(res, 404, { error: { message: `not found: ${req.method} ${url.pathname}` } })
})

server.listen(PORT, HOST, () => {
  console.log(`e2e-mock-llm listening on http://${HOST}:${PORT}`)
})

for (const sig of ['SIGINT', 'SIGTERM']) {
  process.on(sig, () => {
    server.close(() => process.exit(0))
  })
}
