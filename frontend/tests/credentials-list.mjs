// Run with node tests/credentials-list.mjs after npm ci. No live API calls.
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import ts from 'typescript'

const source = readFileSync(new URL('../src/api/modules.ts', import.meta.url), 'utf8')
const { outputText } = ts.transpileModule(source, {
  compilerOptions: { target: ts.ScriptTarget.ES2022, module: ts.ModuleKind.CommonJS }
})
const api = {}
let calls = []
let replies = []
const mock = {
  async apiGet(url) {
    calls.push(url)
    assert.ok(replies.length, 'unexpected GET ' + url)
    return replies.shift()
  },
  async apiPut(url, data) { return { url, data } },
  async apiDelete(url) { return url },
  async apiPost(url, data) { return { url, data } }
}
new Function('exports', 'require', outputText)(api, name => {
  assert.equal(name, './http')
  return mock
})
const { credentialsAPI, assetsAPI, auditAPI, sftpAPI } = api
const rows = Array.from({ length: 201 }, (_, i) => ({
  id: i + 1, name: '凭证' + (i + 1), username: 'root',
  credential_type: 'ssh_password', status: 1, secret_configured: true
}))
const page = (items, page, total, page_size = 100) => ({
  items, pagination: { page, total, page_size }
})
replies = [page(rows.slice(0, 100), 1, 201), page(rows.slice(100, 200), 2, 201), page(rows.slice(200), 3, 201)]
assert.deepEqual(await credentialsAPI.list(), rows)
assert.deepEqual(calls, [1, 2, 3].map(n => '/credentials?page=' + n + '&page_size=100'))
replies = [rows, page([], 1, 0), { items: rows, total: 201, page: 1, page_size: 201 }, page([], 2, 0)]
assert.deepEqual(await credentialsAPI.list(), rows)
assert.deepEqual(await credentialsAPI.list(), [])
assert.deepEqual(await credentialsAPI.list(), rows)
replies = [page(rows.slice(0, 100), 1, 100), page(rows.slice(99, 102), 2, 3)]
assert.deepEqual(await credentialsAPI.list(), rows.slice(0, 102))
replies = [page(rows.slice(0, 2), 1, 3, 2), page(rows.slice(2, 3), 2, 3, 2)]
assert.deepEqual(await credentialsAPI.list(), rows.slice(0, 3))
replies = [page(rows.slice(0, 2), 1, 4, 2), page(rows.slice(0, 2), 2, 4, 2)]
await assert.rejects(credentialsAPI.list(), /重复页面/)
replies = [{ items: null }]
await assert.rejects(credentialsAPI.list(), /格式异常/)
replies = [page([{ id: 1 }], 2, 88, 20), page([], 2, 92), { items: [], total: 15 }, { items: [], path: '/', total: 0 }]
assert.equal((await assetsAPI.list({ page: 2 })).total, 88)
assert.equal((await auditAPI.list({ page: 2 })).total, 92)
assert.equal((await assetsAPI.list()).total, 15)
assert.equal((await sftpAPI.list(1)).path, '/')
assert.equal(replies.length, 0)
assert.deepEqual(await assetsAPI.bindCredential(7, 101), { url: '/assets/7/credentials', data: { credential_id: 101 } })
assert.deepEqual((await assetsAPI.bindCredential(7, null)).data, { credential_id: null })
const input = { name: '测试', username: 'root', credential_type: 'ssh_password', asset_id: 7, secret: 'fake' }
assert.deepEqual(await credentialsAPI.update(1, input), { url: '/credentials/1', data: input })
assert.deepEqual(await credentialsAPI.create(input), { url: '/credentials', data: input })
assert.equal(await credentialsAPI.delete(1), '/credentials/1')
console.log('PASS 凭证分页、旧版数组、异常响应、资产与审计总数、SFTP、绑定及凭证写入')
