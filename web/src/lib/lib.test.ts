import { describe, expect, it } from 'vitest'
import { ApiError } from './api'
import { bytes, duration, joinPath, niceMax, parentPath, percent, projectName } from './format'
import { describeError, translate } from './i18n'
import { messages } from './messages'

describe('format', () => {
  it('formats sizes', () => {
    expect(bytes(0)).toBe('0 B')
    expect(bytes(1536)).toBe('1.5 KB')
    expect(bytes(8454012928)).toBe('7.9 GB')
    expect(bytes(1023 * 1024)).toBe('1.0 MB')
  })
  it('formats durations and shares', () => {
    expect(duration(90061, 'uz')).toBe('1 kun 1 soat')
    expect(duration(59, 'en')).toBe('0 min')
    expect(percent(4.25)).toBe('4.3%')
    expect(percent(99.6)).toBe('100%')
  })
  it('chooses axis limits above the value', () => {
    for (const n of [0, 1, 900, 1025, 3_000_000, 7e9]) expect(niceMax(n)).toBeGreaterThanOrEqual(n)
  })
  it('suggests project names', () => {
    expect(projectName('https://github.com/user/My.Bot.git')).toBe('my-bot')
    expect(projectName('/home/pi/tg_bot/')).toBe('tg_bot')
    expect(projectName('')).toBe('')
  })
  it('joins paths', () => {
    expect(joinPath('/', 'a')).toBe('/a')
    expect(parentPath('/a')).toBe('/')
    expect(parentPath('/a/b')).toBe('/a')
  })
})

describe('messages', () => {
  it('has both languages with the same placeholders', () => {
    for (const [key, [uz, en]] of Object.entries(messages)) {
      const holes = (s: string) => (s.match(/\{\w+\}/g) ?? []).sort().join()
      expect(uz && en, key).toBeTruthy()
      expect(holes(uz), key).toBe(holes(en))
    }
  })
  it("writes ö instead of o' in Uzbek", () => {
    for (const [key, [uz]] of Object.entries(messages)) expect(uz, key).not.toMatch(/o['‘’ʻ`]/i)
  })
  it('translates API errors and keeps unknown ones', () => {
    expect(translate('en', 'of_total', { total: '8 GB' })).toBe('/ 8 GB')
    expect(describeError('en', new ApiError(409, 'port_busy', 'the port is already in use: 80'))).toBe('Port already in use: 80')
    expect(describeError('uz', new ApiError(500, 'internal', 'docker: boom'))).toBe('docker: boom')
  })
})

describe('GPIO header', () => {
  it('has 40 pins and every GPIO from 0 to 27 once', async () => {
    const { header } = await import('./header')
    expect(header).toHaveLength(40)
    const gpios = header.filter((p) => typeof p === 'number').sort((a, b) => a - b)
    expect(gpios).toEqual(Array.from({ length: 28 }, (_, i) => i))
    expect([header[2], header[7], header[10], header[39]]).toEqual([2, 14, 17, 21])
  })
})
