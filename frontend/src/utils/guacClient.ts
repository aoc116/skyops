export interface GuacInstruction {
  elements: string[]
}

export interface GuacClientOptions {
  canvas: HTMLCanvasElement
  onStatus?: (status: GuacStatus) => void
  onError?: (message: string) => void
  onClipboard?: (text: string) => void
  onResolution?: (width: number, height: number) => void
  relayLatencyMs?: number
}

export type GuacStatus =
  | 'connecting'
  | 'connected'
  | 'disconnected'
  | 'error'

interface GuacImageStream {
  layer: string
  x: number
  y: number
  mimeType: string
  chunks: Uint8Array[]
}

interface GuacLayer {
  canvas: HTMLCanvasElement
  context: CanvasRenderingContext2D
}

const MAX_FRAME_SIZE = 16 * 1024 * 1024
const MAX_ELEMENT_SIZE = 8 * 1024 * 1024

const KEY_SYMBOLS: Record<string, number> = {
  Backspace: 0xff08,
  Tab: 0xff09,
  Enter: 0xff0d,
  Escape: 0xff1b,
  Delete: 0xffff,
  Insert: 0xff63,
  Home: 0xff50,
  End: 0xff57,
  PageUp: 0xff55,
  PageDown: 0xff56,
  ArrowLeft: 0xff51,
  ArrowUp: 0xff52,
  ArrowRight: 0xff53,
  ArrowDown: 0xff54,
  ShiftLeft: 0xffe1,
  ShiftRight: 0xffe2,
  ControlLeft: 0xffe3,
  ControlRight: 0xffe4,
  AltLeft: 0xffe9,
  AltRight: 0xffea,
  MetaLeft: 0xffeb,
  MetaRight: 0xffec,
  CapsLock: 0xffe5,
  Space: 0x20,
  F1: 0xffbe,
  F2: 0xffbf,
  F3: 0xffc0,
  F4: 0xffc1,
  F5: 0xffc2,
  F6: 0xffc3,
  F7: 0xffc4,
  F8: 0xffc5,
  F9: 0xffc6,
  F10: 0xffc7,
  F11: 0xffc8,
  F12: 0xffc9
}

const utf8Encoder = new TextEncoder()
const utf8Decoder = new TextDecoder()

export function encodeGuacInstruction(
  elements: string[]
): Uint8Array {
  if (elements.length === 0 || elements.length > 128) {
    throw new Error('Guacamole 指令元素数量无效')
  }

  const parts: Uint8Array[] = []
  let total = 1

  for (let index = 0; index < elements.length; index += 1) {
    const element = elements[index]
    const bytes = utf8Encoder.encode(element)

    if (bytes.length > MAX_ELEMENT_SIZE) {
      throw new Error('Guacamole 指令元素过大')
    }

    const prefix = utf8Encoder.encode(
      `${bytes.length}.`
    )

    parts.push(prefix, bytes)

    total += prefix.length + bytes.length

    if (index < elements.length - 1) {
      parts.push(new Uint8Array([44]))
      total += 1
    }
  }

  total += 1

  if (total > MAX_FRAME_SIZE) {
    throw new Error('Guacamole 指令超过最大长度')
  }

  const output = new Uint8Array(total)
  let offset = 0

  for (const part of parts) {
    output.set(part, offset)
    offset += part.length
  }

  output[offset] = 59

  return output
}

function parseOne(
  input: Uint8Array,
  start: number
): {
  instruction?: GuacInstruction
  next: number
} {
  const elements: string[] = []
  let position = start

  while (position < input.length) {
    const lengthStart = position

    while (
      position < input.length &&
      input[position] >= 48 &&
      input[position] <= 57
    ) {
      position += 1
    }

    if (position >= input.length) {
      return { next: start }
    }

    if (input[position] !== 46) {
      throw new Error('Guacamole 指令长度格式错误')
    }

    if (position === lengthStart) {
      throw new Error('Guacamole 指令长度为空')
    }

    const lengthText = utf8Decoder.decode(
      input.subarray(lengthStart, position)
    )

    if (lengthText.length > 9) {
      throw new Error('Guacamole 指令长度过大')
    }

    const length = Number(lengthText)

    if (
      !Number.isSafeInteger(length) ||
      length < 0 ||
      length > MAX_ELEMENT_SIZE
    ) {
      throw new Error('Guacamole 指令长度无效')
    }

    position += 1

    if (input.length - position < length) {
      return { next: start }
    }

    const elementBytes = input.subarray(
      position,
      position + length
    )

    elements.push(utf8Decoder.decode(elementBytes))

    if (elements.length > 128) {
      throw new Error('Guacamole 指令元素过多')
    }

    position += length

    if (position >= input.length) {
      return { next: start }
    }

    const separator = input[position]

    if (separator === 59) {
      position += 1

      return {
        instruction: { elements },
        next: position
      }
    }

    if (separator !== 44) {
      throw new Error('Guacamole 指令分隔符错误')
    }

    position += 1
  }

  return { next: start }
}

export function decodeGuacInstructions(
  input: Uint8Array
): {
  instructions: GuacInstruction[]
  remainder: Uint8Array
} {
  const instructions: GuacInstruction[] = []

  let position = 0

  while (position < input.length) {
    const result = parseOne(input, position)

    if (!result.instruction) {
      break
    }

    instructions.push(result.instruction)
    position = result.next
  }

  const remainder = input.slice(position)

  if (remainder.length > MAX_FRAME_SIZE) {
    throw new Error('Guacamole 缓冲区超过最大长度')
  }

  return {
    instructions,
    remainder
  }
}

export class GuacClient {
  private readonly canvas: HTMLCanvasElement
  private readonly context: CanvasRenderingContext2D

  private readonly options: GuacClientOptions

  private socket?: WebSocket

  private buffer = new Uint8Array(0)

  private readonly layers = new Map<string, GuacLayer>()

  private readonly streams = new Map<string, GuacImageStream>()

  private readonly pressedKeys = new Set<number>()

  private width = 1280
  private height = 800

  private connected = false
  private closed = false

  private pointerMask = 0

  private readonly resizeObserver: ResizeObserver

  private readonly abortController = new AbortController()

  private lastSync = 0

  private relayLatency = -1

  constructor(options: GuacClientOptions) {
    this.options = options
    this.canvas = options.canvas

    const context = this.canvas.getContext('2d', {
      alpha: false
    })

    if (!context) {
      throw new Error('浏览器不支持 Canvas 2D')
    }

    this.context = context

    this.relayLatency = options.relayLatencyMs ?? -1

    this.canvas.tabIndex = 0
    this.canvas.style.outline = 'none'
    this.canvas.style.touchAction = 'none'

    this.resizeObserver = new ResizeObserver(() => {
      this.updateCanvasDisplay()
    })

    this.resizeObserver.observe(this.canvas)

    this.initializeEvents()
    this.initializeLayers()
    this.updateCanvasDisplay()
  }

  private initializeLayers(): void {
    const baseCanvas = document.createElement('canvas')

    baseCanvas.width = this.width
    baseCanvas.height = this.height

    const baseContext = baseCanvas.getContext('2d')

    if (!baseContext) {
      throw new Error('无法创建基础桌面图层')
    }

    baseContext.fillStyle = '#000000'
    baseContext.fillRect(0, 0, this.width, this.height)

    this.layers.set('0', {
      canvas: baseCanvas,
      context: baseContext
    })

    this.composite()
  }

  private clearCanvas(): void {
    this.context.fillStyle = '#000000'
    this.context.fillRect(
      0,
      0,
      this.canvas.width || this.width,
      this.canvas.height || this.height
    )
  }

  connect(url: string, ticket?: string): void {
    if (this.closed) {
      throw new Error('Guacamole 客户端已经关闭')
    }

    if (this.socket) {
      this.disconnect()
    }

    this.setStatus('connecting')

    const socket = new WebSocket(url)

    socket.binaryType = 'arraybuffer'

    this.socket = socket

    socket.onopen = () => {
      if (this.socket !== socket) return

      if (ticket) {
        socket.send(JSON.stringify({ type: 'auth', ticket }))
      }

      this.setStatus('connected')
      this.canvas.focus()
    }

    socket.onmessage = event => {
      if (this.socket !== socket) return

      if (event.data instanceof ArrayBuffer) {
        this.receive(new Uint8Array(event.data))
        return
      }

      if (event.data instanceof Blob) {
        void event.data.arrayBuffer().then(buffer => {
          if (this.socket === socket) {
            this.receive(new Uint8Array(buffer))
          }
        })
      }
    }

    socket.onerror = () => {
      if (this.socket !== socket) return

      this.options.onError?.('RDP WebSocket 连接异常')
      this.setStatus('error')
    }

    socket.onclose = () => {
      if (this.socket !== socket) return

      this.socket = undefined
      this.connected = false
      this.releasePressedKeys()
      this.setStatus('disconnected')
    }
  }

  private receive(data: Uint8Array): void {
    if (this.closed) return

    if (this.buffer.length + data.length > MAX_FRAME_SIZE) {
      this.options.onError?.('Guacamole 数据超过缓冲区限制')
      this.disconnect()
      return
    }

    const merged = new Uint8Array(
      this.buffer.length + data.length
    )

    merged.set(this.buffer, 0)
    merged.set(data, this.buffer.length)

    try {
      const decoded = decodeGuacInstructions(merged)

      this.buffer = decoded.remainder

      for (const instruction of decoded.instructions) {
        this.handleInstruction(instruction)
      }
    } catch (error) {
      this.options.onError?.(
        error instanceof Error
          ? error.message
          : 'Guacamole 协议解析失败'
      )

      this.setStatus('error')
    }
  }

  private handleInstruction(
    instruction: GuacInstruction
  ): void {
    const [opcode, ...args] = instruction.elements

    switch (opcode) {
      case 'ready':
        this.connected = true
        this.setStatus('connected')
        break

      case 'size':
        this.handleSize(args)
        break

      case 'img':
        this.handleImage(args)
        break

      case 'blob':
        this.handleBlob(args)
        break

      case 'end':
        void this.handleEnd(args)
        break

      case 'rect':
        this.handleRect(args)
        break

      case 'cfill':
        this.handleColorFill(args)
        break

      case 'copy':
        this.handleCopy(args)
        break

      case 'dispose':
        this.handleDispose(args)
        break

      case 'cursor':
        this.handleCursor(args)
        break

      case 'clipboard':
        this.handleClipboard(args)
        break

      case 'sync':
        this.handleSync(args)
        break

      case 'error':
        this.handleError(args)
        break

      case 'ack':
        break

      case 'nop':
        break

      case 'png':
        this.handlePNG(args)
        break

      case 'jpeg':
        this.handleJPEG(args)
        break

      case 'identity':
        break

      default:
        break
    }
  }

  private number(value: string, fallback = 0): number {
    const result = Number(value)

    return Number.isFinite(result) ? result : fallback
  }

  private getLayer(id: string): GuacLayer {
    const existing = this.layers.get(id)

    if (existing) return existing

    const layerCanvas = document.createElement('canvas')

    layerCanvas.width = this.width
    layerCanvas.height = this.height

    const context = layerCanvas.getContext('2d')

    if (!context) {
      throw new Error('无法创建 Guacamole 绘图图层')
    }

    const layer: GuacLayer = {
      canvas: layerCanvas,
      context
    }

    this.layers.set(id, layer)

    return layer
  }

  private handleSize(args: string[]): void {
    // Guacamole size instruction: size,layer,width,height
    const layerID = args[0] || '0'
    const width = this.number(args[1])
    const height = this.number(args[2])

    if (
      width < 1 ||
      height < 1 ||
      width > 8192 ||
      height > 8192
    ) {
      return
    }

    const layer = this.getLayer(layerID)

    layer.canvas.width = width
    layer.canvas.height = height

    if (layerID === '0') {
      this.width = width
      this.height = height

      this.canvas.width = width
      this.canvas.height = height

      this.options.onResolution?.(width, height)
    }

    this.composite()
    this.updateCanvasDisplay()
  }

  private handleImage(args: string[]): void {
    // Guacamole img instruction: img,stream,mimetype,mask,layer,x,y
    if (args.length < 6) return

    const streamID = args[0]
    const mimeType = args[1]
    const layer = args[3]

    const x = this.number(args[4])
    const y = this.number(args[5])

    if (
      !mimeType.startsWith('image/') ||
      streamID.length > 128
    ) {
      return
    }

    this.streams.set(streamID, {
      layer,
      x,
      y,
      mimeType,
      chunks: []
    })
  }

  private handleBlob(args: string[]): void {
    if (args.length < 2) return

    const stream = this.streams.get(args[0])

    if (!stream) return

    if (stream.chunks.length >= 4096) {
      this.streams.delete(args[0])
      return
    }

    try {
      const binary = atob(args[1])

      const bytes = new Uint8Array(binary.length)

      for (let i = 0; i < binary.length; i += 1) {
        bytes[i] = binary.charCodeAt(i)
      }

      stream.chunks.push(bytes)
    } catch {
      this.streams.delete(args[0])
    }
  }

  private async handleEnd(args: string[]): Promise<void> {
    const id = args[0]

    const stream = this.streams.get(id)

    if (!stream) return

    this.streams.delete(id)

    const total = stream.chunks.reduce(
      (sum, chunk) => sum + chunk.length,
      0
    )

    if (total > MAX_FRAME_SIZE) return

    const data = new Uint8Array(total)

    let offset = 0

    for (const chunk of stream.chunks) {
      data.set(chunk, offset)
      offset += chunk.length
    }

    try {
      const bitmap = await createImageBitmap(
        new Blob([
          data.buffer.slice(
            data.byteOffset,
            data.byteOffset + data.byteLength
          ) as ArrayBuffer
        ], {
          type: stream.mimeType
        })
      )

      const layer = this.getLayer(stream.layer)

      layer.context.drawImage(
        bitmap,
        stream.x,
        stream.y
      )

      bitmap.close()

      this.composite()
    } catch {
      this.options.onError?.('远程图像解码失败')
    }
  }

  private handleRect(args: string[]): void {
    if (args.length < 5) return

    const layer = this.getLayer(args[0])

    const x = this.number(args[1])
    const y = this.number(args[2])
    const width = this.number(args[3])
    const height = this.number(args[4])

    if (width <= 0 || height <= 0) return

    layer.context.fillStyle = '#000000'

    layer.context.fillRect(
      x,
      y,
      width,
      height
    )

    this.composite()
  }

  private handleColorFill(args: string[]): void {
    if (args.length < 6) return

    const layer = this.getLayer(args[0])
    const operation = args[1]

    const r = this.number(args[2])
    const g = this.number(args[3])
    const b = this.number(args[4])
    const a = this.number(args[5], 255)

    const color = `rgba(${r},${g},${b},${a / 255})`

    if (operation === '0') {
      layer.context.fillStyle = color
      layer.context.fillRect(
        0,
        0,
        layer.canvas.width,
        layer.canvas.height
      )
    } else if (operation === '1') {
      layer.context.fillStyle = color
      layer.context.fillRect(
        0,
        0,
        layer.canvas.width,
        layer.canvas.height
      )
    }

    this.composite()
  }

  private handleCopy(args: string[]): void {
    // Guacamole copy: srclayer,srcx,srcy,width,height,mask,dstlayer,dstx,dsty
    if (args.length < 9) return

    const source = this.getLayer(args[0])

    const sourceX = this.number(args[1])
    const sourceY = this.number(args[2])
    const width = this.number(args[3])
    const height = this.number(args[4])

    const destination = this.getLayer(args[6])

    const destinationX = this.number(args[7])
    const destinationY = this.number(args[8])

    if (
      width <= 0 ||
      height <= 0 ||
      width > this.width ||
      height > this.height
    ) {
      return
    }

    const temporary = document.createElement('canvas')

    temporary.width = width
    temporary.height = height

    const context = temporary.getContext('2d')

    if (!context) return

    context.drawImage(
      source.canvas,
      sourceX,
      sourceY,
      width,
      height,
      0,
      0,
      width,
      height
    )

    destination.context.drawImage(
      temporary,
      destinationX,
      destinationY
    )

    this.composite()
  }

  private handleDispose(args: string[]): void {
    if (!args[0] || args[0] === '0') return

    this.layers.delete(args[0])
    this.composite()
  }

  private handleCursor(args: string[]): void {
    if (args.length < 5) return

    const width = this.number(args[2])
    const height = this.number(args[3])

    if (width <= 0 || height <= 0) {
      this.canvas.style.cursor = 'default'
      return
    }

    this.canvas.style.cursor = 'crosshair'
  }

  private handleClipboard(args: string[]): void {
    const text = args.join(',')

    this.options.onClipboard?.(text)

    if (navigator.clipboard && text) {
      void navigator.clipboard.writeText(text).catch(() => {
        this.options.onError?.('浏览器拒绝写入剪贴板')
      })
    }
  }

  private handleSync(args: string[]): void {
    if (args.length === 0) return

    const timestamp = this.number(args[0])

    if (timestamp > 0) {
      this.lastSync = timestamp
    }

    this.send(['sync', String(Date.now())])
  }

  private handleError(args: string[]): void {
    const message = args[0] || '远程桌面发生错误'

    this.options.onError?.(message)
    this.setStatus('error')
  }

  private handlePNG(args: string[]): void {
    if (args.length < 4) return

    const layer = this.getLayer(args[0])

    const x = this.number(args[1])
    const y = this.number(args[2])
    const data = args[3]

    void this.drawDataURL(
      layer,
      x,
      y,
      `data:image/png;base64,${data}`
    )
  }

  private handleJPEG(args: string[]): void {
    if (args.length < 4) return

    const layer = this.getLayer(args[0])

    const x = this.number(args[1])
    const y = this.number(args[2])
    const data = args[3]

    void this.drawDataURL(
      layer,
      x,
      y,
      `data:image/jpeg;base64,${data}`
    )
  }

  private async drawDataURL(
    layer: GuacLayer,
    x: number,
    y: number,
    source: string
  ): Promise<void> {
    try {
      const image = new Image()

      await new Promise<void>((resolve, reject) => {
        image.onload = () => resolve()
        image.onerror = () => reject(
          new Error('image load failed')
        )
        image.src = source
      })

      layer.context.drawImage(image, x, y)

      this.composite()
    } catch {
      this.options.onError?.('图像绘制失败')
    }
  }

  private composite(): void {
    this.context.clearRect(
      0,
      0,
      this.canvas.width,
      this.canvas.height
    )

    for (const layer of this.layers.values()) {
      this.context.drawImage(
        layer.canvas,
        0,
        0
      )
    }
  }

  private updateCanvasDisplay(): void {
    this.canvas.style.width = '100%'
    this.canvas.style.height = 'auto'
    this.canvas.style.maxHeight = '100%'
    this.canvas.style.objectFit = 'contain'
  }

  private initializeEvents(): void {
    const signal = this.abortController.signal

    this.canvas.addEventListener(
      'keydown',
      event => {
        if (event.repeat) return

        const keysym = this.keySym(event)

        if (!keysym) return

        this.pressedKeys.add(keysym)

        this.send([
          'key',
          String(keysym),
          '1'
        ])

        event.preventDefault()
      },
      { signal }
    )

    this.canvas.addEventListener(
      'keyup',
      event => {
        const keysym = this.keySym(event)

        if (!keysym) return

        this.pressedKeys.delete(keysym)

        this.send([
          'key',
          String(keysym),
          '0'
        ])

        event.preventDefault()
      },
      { signal }
    )

    this.canvas.addEventListener(
      'blur',
      () => {
        this.releasePressedKeys()
      },
      { signal }
    )

    this.canvas.addEventListener(
      'pointermove',
      event => {
        this.sendMouse(event)
      },
      { signal }
    )

    this.canvas.addEventListener(
      'pointerdown',
      event => {
        this.canvas.focus()

        this.canvas.setPointerCapture(event.pointerId)

        if (event.button === 0) this.pointerMask |= 1
        if (event.button === 2) this.pointerMask |= 4
        if (event.button === 1) this.pointerMask |= 2

        this.sendMouse(event)

        event.preventDefault()
      },
      { signal }
    )

    this.canvas.addEventListener(
      'pointerup',
      event => {
        if (event.button === 0) this.pointerMask &= ~1
        if (event.button === 2) this.pointerMask &= ~4
        if (event.button === 1) this.pointerMask &= ~2

        this.sendMouse(event)

        event.preventDefault()
      },
      { signal }
    )

    this.canvas.addEventListener(
      'wheel',
      event => {
        const mask = event.deltaY < 0 ? 8 : 16

        this.pointerMask |= mask

        this.sendMouse(event)

        this.pointerMask &= ~mask

        this.sendMouse(event)

        event.preventDefault()
      },
      {
        signal,
        passive: false
      }
    )

    this.canvas.addEventListener(
      'contextmenu',
      event => event.preventDefault(),
      { signal }
    )
  }

  private keySym(event: KeyboardEvent): number {
    const known = KEY_SYMBOLS[event.code]

    if (known !== undefined) return known

    if (event.key.length === 1) {
      return event.key.codePointAt(0) || 0
    }

    return 0
  }

  private sendMouse(event: PointerEvent | WheelEvent): void {
    const rect = this.canvas.getBoundingClientRect()

    if (rect.width <= 0 || rect.height <= 0) return

    const x = Math.round(
      (event.clientX - rect.left) *
      this.width / rect.width
    )

    const y = Math.round(
      (event.clientY - rect.top) *
      this.height / rect.height
    )

    this.send([
      'mouse',
      String(x),
      String(y),
      String(this.pointerMask)
    ])
  }

  send(elements: string[]): void {
    if (
      !this.socket ||
      this.socket.readyState !== WebSocket.OPEN
    ) {
      return
    }

    try {
      const encoded = encodeGuacInstruction(elements)

      this.socket.send(encoded)
    } catch (error) {
      this.options.onError?.(
        error instanceof Error
          ? error.message
          : '指令发送失败'
      )
    }
  }

  async sendClipboard(text: string): Promise<void> {
    if (!text) return

    const encoded = utf8Encoder.encode(text)

    const streamID = `clipboard-${Date.now()}`

    this.send([
      'clipboard',
      streamID,
      'text/plain'
    ])

    const chunkSize = 48 * 1024

    for (let offset = 0; offset < encoded.length; offset += chunkSize) {
      const chunk = encoded.subarray(
        offset,
        Math.min(offset + chunkSize, encoded.length)
      )

      let binary = ''

      for (let i = 0; i < chunk.length; i += 1) {
        binary += String.fromCharCode(chunk[i])
      }

      this.send([
        'blob',
        streamID,
        btoa(binary)
      ])
    }

    this.send([
      'end',
      streamID
    ])
  }

  async readBrowserClipboard(): Promise<string> {
    if (!navigator.clipboard) {
      throw new Error('浏览器不支持剪贴板 API')
    }

    return navigator.clipboard.readText()
  }

  async sendBrowserClipboard(): Promise<void> {
    const text = await this.readBrowserClipboard()

    await this.sendClipboard(text)
  }

  sendCtrlAltDelete(): void {
    const keys = [
      0xffe3,
      0xffe9,
      0xffff
    ]

    for (const key of keys) {
      this.send(['key', String(key), '1'])
    }

    for (const key of [...keys].reverse()) {
      this.send(['key', String(key), '0'])
    }
  }

  getRelayLatency(): number {
    return this.relayLatency
  }

  setRelayLatency(value: number): void {
    this.relayLatency = value
  }

  private setStatus(status: GuacStatus): void {
    this.options.onStatus?.(status)
  }

  private releasePressedKeys(): void {
    const socket = this.socket

    if (socket?.readyState === WebSocket.OPEN) {
      for (const key of this.pressedKeys) {
        try {
          socket.send(
            encodeGuacInstruction([
              'key',
              String(key),
              '0'
            ])
          )
        } catch {
          break
        }
      }
    }

    this.pressedKeys.clear()
  }

  disconnect(): void {
    const socket = this.socket

    this.releasePressedKeys()

    this.socket = undefined
    this.connected = false

    if (
      socket &&
      (
        socket.readyState === WebSocket.OPEN ||
        socket.readyState === WebSocket.CONNECTING
      )
    ) {
      socket.close(1000, 'user disconnected')
    }

    this.setStatus('disconnected')
  }

  dispose(): void {
    if (this.closed) return

    this.closed = true

    this.disconnect()

    this.resizeObserver.disconnect()
    this.abortController.abort()

    this.layers.clear()
    this.streams.clear()
    this.buffer = new Uint8Array(0)

    this.canvas.style.cursor = 'default'
  }
}
