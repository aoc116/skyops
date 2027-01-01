<template>
  <div class="app-page">
    <div class="page-header">
      <div>
        <h1 class="page-title">资产管理</h1>
        <p class="page-description">
          统一维护服务器、管理面板和 CDN 主控资产
        </p>
      </div>

      <div class="header-actions">
        <el-button
          v-if="auth.hasPermission('hardening.policy.write') || auth.hasPermission('hardening.read')"
          :icon="Setting"
          @click="policiesVisible = true"
        >
          固定端口与白名单策略模板
        </el-button>

        <el-button
          v-if="auth.hasPermission('assets.write')"
          type="primary"
          plain
          @click="batchImportOpen = true"
        >
          批量导入
        </el-button>

        <el-button
          v-if="auth.hasPermission('assets.write')"
          type="primary"
          :icon="Plus"
          @click="openCreate"
        >
          新建资产
        </el-button>
      </div>
    </div>

    <div class="asset-management-layout">
      <aside class="asset-group-sidebar">
        <div class="group-sidebar-header">
          <strong>资产分组</strong>

          <el-button
            v-if="auth.hasPermission('assets.write')"
            text
            type="primary"
            :icon="Plus"
            @click="openCreateGroup"
          >
            新建
          </el-button>
        </div>

        <button
          class="group-nav-item"
          :class="{ active: selectedGroupID === undefined }"
          @click="selectAssetGroup(undefined)"
        >
          <span class="group-nav-icon">
            <el-icon><Files /></el-icon>
            全部资产
          </span>

          <span class="group-count">
            {{ groupTotalCount }}
          </span>
        </button>

        <button
          class="group-nav-item"
          :class="{ active: selectedGroupID === 'ungrouped' }"
          @click="selectAssetGroup('ungrouped')"
        >
          <span class="group-nav-icon">
            <el-icon><FolderOpened /></el-icon>
            未分组
          </span>

          <span class="group-count">
            {{ groupUngroupedCount }}
          </span>
        </button>

        <el-divider />

        <div class="custom-group-heading">
          <span>自定义分组</span>
          <span>{{ groupList.length }}</span>
        </div>

        <div class="custom-group-list">
          <div
            v-for="group in groupList"
            :key="group.id"
            class="custom-group-item"
            :class="{ active: selectedGroupID === group.id }"
          >
            <button
              class="group-select-button"
              @click="selectAssetGroup(group.id)"
            >
              <span
                class="group-color-dot"
                :style="{ backgroundColor: group.color }"
              />

              <span class="group-name">
                {{ group.name }}
              </span>

              <span class="group-count">
                {{ group.asset_count }}
              </span>
            </button>

            <el-dropdown
              v-if="auth.hasPermission('assets.write')"
              trigger="click"
              @command="command => handleGroupCommand(String(command), group)"
            >
              <el-button
                text
                size="small"
                class="group-more-button"
              >
                <el-icon><MoreFilled /></el-icon>
              </el-button>

              <template #dropdown>
                <el-dropdown-menu>
                  <el-dropdown-item command="edit">
                    编辑分组
                  </el-dropdown-item>

                  <el-dropdown-item command="delete" divided>
                    删除分组
                  </el-dropdown-item>
                </el-dropdown-menu>
              </template>
            </el-dropdown>
          </div>
        </div>
      </aside>

      <div class="asset-list-content">
    <el-card shadow="never" class="filter-card">
      <div class="toolbar">
        <el-input
          v-model="filters.keyword"
          placeholder="搜索名称、编码、IP 或地址"
          clearable
          :prefix-icon="Search"
          style="width: 250px"
          @keyup.enter="loadAssets"
          @clear="loadAssets"
        />

        <el-select
          v-model="filters.type"
          clearable
          placeholder="全部资产类型"
          style="width: 160px"
          @change="loadAssets"
        >
          <el-option label="服务器" value="server" />
          <el-option label="云服务器" value="cloud" />
          <el-option label="管理面板" value="panel" />
          <el-option label="CDN 主控" value="cdn_master" />
          <el-option label="CDN 节点" value="cdn_node" />
        </el-select>

        <el-select
          v-model="filters.status"
          clearable
          placeholder="全部状态"
          style="width: 130px"
          @change="loadAssets"
        >
          <el-option label="启用" :value="1" />
          <el-option label="禁用" :value="0" />
        </el-select>

        <el-button type="primary" :icon="Search" @click="loadAssets">
          查询
        </el-button>

        <el-button :icon="Refresh" @click="resetFilters">
          重置
        </el-button>
      </div>
    </el-card>

    <el-card shadow="never" class="table-card">
      <div
        v-if="selectedAssetIDs.length > 0"
        class="batch-group-toolbar"
      >
        <div>
          已选择
          <strong>{{ selectedAssetIDs.length }}</strong>
          台资产
        </div>

        <div class="batch-group-actions">
          <el-button
            v-if="auth.hasPermission('assets.write')"
            type="primary"
            :icon="FolderOpened"
            @click="openBatchGroup"
          >
            批量调整分组
          </el-button>

          <el-button
            text
            @click="selectedAssetIDs = []"
          >
            取消选择
          </el-button>
        </div>
      </div>

      <div class="table-heading">
        <div>
          <strong>资产列表</strong>
          <span>共 {{ total }} 项资产</span>
        </div>
      </div>

      <el-table
        v-loading="loading"
        :data="items"
        row-key="id"
        stripe
        empty-text="暂无资产，请先添加服务器或管理面板"
        @selection-change="handleAssetSelection"
      >
        <el-table-column
          type="selection"
          width="48"
          reserve-selection
        />

        <el-table-column label="资产信息" min-width="210">
          <template #default="{ row }">
            <div class="asset-info">
              <div class="asset-avatar" :class="typeClass(row.type)">
                <el-icon><component :is="typeIcon(row.type)" /></el-icon>
              </div>

              <div>
                <strong>{{ row.name }}</strong>
                <small>{{ row.code }}</small>
              </div>
            </div>
          </template>
        </el-table-column>

        <el-table-column label="类型" width="125">
          <template #default="{ row }">
            <el-tag effect="plain" size="small">
              {{ typeName(row.type) }}
            </el-tag>
          </template>
        </el-table-column>

        <el-table-column label="所属分组" width="125">
          <template #default="{ row }">
            <el-tag
              v-if="row.group_id"
              size="small"
              effect="plain"
              :color="getGroupColor(row.group_id)"
              :style="{
                color: '#fff',
                borderColor: getGroupColor(row.group_id)
              }"
            >
              {{ row.group_name || getGroupName(row.group_id) }}
            </el-tag>

            <span
              v-else
              class="ungrouped-label"
            >
              未分组
            </span>
          </template>
        </el-table-column>

        <el-table-column label="服务商" width="115">
          <template #default="{ row }">
            {{ providerName(row.provider) }}
          </template>
        </el-table-column>

        <el-table-column label="连接地址" min-width="190">
          <template #default="{ row }">
            <span class="mono">{{ row.host }}<span v-if="row.port">:{{ row.port }}</span></span>
          </template>
        </el-table-column>

        <el-table-column label="凭证" width="100">
          <template #default="{ row }">
            <el-tag
              size="small"
              :type="row.credential_configured || row.credential_id ? 'success' : 'warning'"
            >
              {{ row.credential_configured || row.credential_id ? '已绑定' : '未绑定' }}
            </el-tag>
          </template>
        </el-table-column>

        <el-table-column label="首次安全加固" min-width="150">
          <template #default="{ row }">
            <div class="hardening-status">
              <el-tag
                size="small"
                :type="hardeningBadgeType(row as Asset)"
              >
                {{ hardeningBadgeLabel(row as Asset) }}
              </el-tag>
              <small>
                {{ hardeningTimes[(row as Asset).id]
                  ? formatHardeningDate(hardeningTimes[(row as Asset).id])
                  : '尚无加固记录' }}
              </small>
            </div>
          </template>
        </el-table-column>

        <el-table-column label="系统指标" min-width="240">
          <template #default="{ row }">
            <template v-if="isLinuxAssetType((row as Asset).type, (row as Asset).metadata)">
              <el-popover
                v-if="(row as Asset).last_metrics"
                placement="left"
                :width="320"
                trigger="hover"
              >
                <template #reference>
                  <div class="metrics-summary" @click="showMetrics(row as Asset)">
                    <div class="metric-summary-line">
                      <span>负载</span>
                      <strong>
                        {{ formatMetricNumber((row as Asset).last_metrics!.load_1m) }}
                        /
                        {{ formatMetricNumber((row as Asset).last_metrics!.load_5m) }}
                        /
                        {{ formatMetricNumber((row as Asset).last_metrics!.load_15m) }}
                      </strong>
                    </div>
                    <div class="metric-summary-line">
                      <span>内存</span>
                      <strong>{{ (row as Asset).last_metrics!.mem_usage_percent.toFixed(1) }}%</strong>
                    </div>
                    <div class="metric-summary-line">
                      <span>硬盘</span>
                      <strong>
                        {{ (row as Asset).last_metrics!.disk_used_gb.toFixed(1) }}
                        /
                        {{ (row as Asset).last_metrics!.disk_total_gb.toFixed(1) }} GB
                      </strong>
                    </div>
                    <div class="metric-summary-line">
                      <span>带宽 ↓ / ↑</span>
                      <strong>
                        {{ formatBandwidth((row as Asset).last_metrics!.net_rx_mbps) }}
                        /
                        {{ formatBandwidth((row as Asset).last_metrics!.net_tx_mbps) }}
                      </strong>
                    </div>
                    <el-button link type="primary" size="small" @click.stop="showMetrics(row as Asset)">
                      详细指标
                    </el-button>
                  </div>
                </template>
                <div class="metrics-popover">
                  <div>运行时间：{{ (row as Asset).last_metrics!.uptime_human }}</div>
                  <div
                    v-for="disk in (row as Asset).last_metrics!.disks"
                    :key="disk.mount"
                  >
                    {{ disk.mount }} · {{ disk.used_gb.toFixed(1) }} / {{ disk.total_gb.toFixed(1) }} GB
                  </div>
                </div>
              </el-popover>

              <el-tooltip
                v-else-if="(row as Asset).metrics_error"
                :content="(row as Asset).metrics_error"
              >
                <span class="metrics-unavailable">在线 · 指标暂不可用</span>
              </el-tooltip>

              <span v-else class="metrics-unavailable">等待首次采集</span>
            </template>

            <span
              v-else-if="isWindowsAssetType((row as Asset).type, (row as Asset).metadata)"
              class="metrics-unavailable"
            >
              —
            </span>

            <span v-else class="metrics-unavailable">不适用</span>
          </template>
        </el-table-column>

        <el-table-column label="健康状态" width="105">
          <template #default="{ row }">
            <el-tag
              size="small"
              :type="healthType(row.last_health_status)"
            >
              {{ healthName(row.last_health_status) }}
            </el-tag>
          </template>
        </el-table-column>

        <el-table-column label="状态" width="85">
          <template #default="{ row }">
            <el-tag
              size="small"
              :type="row.status === 1 ? 'success' : 'info'"
            >
              {{ row.status === 1 ? '启用' : '禁用' }}
            </el-tag>
          </template>
        </el-table-column>

        <el-table-column
          v-if="auth.hasPermission('assets.write') || auth.hasPermission('assets.read')"
          label="操作"
          width="420"
          fixed="right"
        >
          <template #default="{ row }">
            <div class="action-group">
              <el-button
                v-if="isLinuxAsset(row as Asset) && auth.hasPermission('remote.terminal')"
                link
                type="primary"
                @click="openTerminal(row as Asset)"
              >
                SSH 终端
              </el-button>

              <el-button
                v-if="isLinuxAsset(row as Asset) && auth.hasPermission('remote.files.read')"
                link
                type="primary"
                @click="openFiles(row as Asset)"
              >
                SFTP 文件
              </el-button>

              <el-dropdown
                v-if="isWindowsAsset(row as Asset) && auth.hasPermission('remote.rdp')"
                @command="command => openRDP(row as Asset, String(command))"
              >
                <el-button link type="primary">
                  RDP 桌面
                  <el-icon><ArrowDown /></el-icon>
                </el-button>

                <template #dropdown>
                  <el-dropdown-menu>
                    <el-dropdown-item command="auto">自动选优中转</el-dropdown-item>
                    <el-dropdown-item command="manual">手动指定中转</el-dropdown-item>
                    <el-dropdown-item command="default">资产默认中转</el-dropdown-item>
                  </el-dropdown-menu>
                </template>
              </el-dropdown>

              <el-button
                v-if="auth.hasPermission('hardening.execute') && isRemoteAsset(row as Asset)"
                link
                :type="isHardened(row as Asset) ? 'success' : 'warning'"
                @click="openHardening(row as Asset)"
              >
                {{ isHardened(row as Asset) ? '加固详情' : '安全加固' }}
              </el-button>

              <el-button
                link
                type="primary"
                :loading="testingID === row.id"
                @click="testAsset(row as Asset)"
              >
                测试
              </el-button>

              <el-button
                link
                type="primary"
                :loading="healthID === row.id"
                @click="checkHealth(row as Asset)"
              >
                健康
              </el-button>

              <el-dropdown
                v-if="auth.hasPermission('assets.write')"
                trigger="click"
                @command="command => handleAction(command, row as Asset)"
              >
                <el-button link type="primary">
                  更多<el-icon><ArrowDown /></el-icon>
                </el-button>

                <template #dropdown>
                  <el-dropdown-menu>
                    <el-dropdown-item v-if="auth.hasPermission('credentials.use')" command="credential">
                      绑定凭证
                    </el-dropdown-item>
                    <el-dropdown-item command="edit">
                      编辑资产
                    </el-dropdown-item>
                    <el-dropdown-item command="delete" divided>
                      删除资产
                    </el-dropdown-item>
                  </el-dropdown-menu>
                </template>
              </el-dropdown>
            </div>
          </template>
        </el-table-column>
      </el-table>

      <div class="table-pagination">
        <el-pagination
          v-model:current-page="page"
          v-model:page-size="pageSize"
          :total="total"
          :page-sizes="[10, 20, 50, 100]"
          layout="total, sizes, prev, pager, next, jumper"
          @change="loadAssets"
        />
      </div>
    </el-card>
      </div>
    </div>

    <el-dialog
      v-model="assetDialog"
      :title="editing ? '编辑资产' : '新建资产'"
      width="min(650px, 96vw)"
      destroy-on-close
    >
      <el-form
        ref="assetFormRef"
        :model="assetForm"
        :rules="assetRules"
        label-width="100px"
      >
        <el-form-item label="资产名称" prop="name">
          <el-input v-model="assetForm.name" maxlength="128" />
        </el-form-item>

        <el-form-item label="资产编码" prop="code">
          <el-input
            v-model="assetForm.code"
            maxlength="128"
            :disabled="editing"
          />
        </el-form-item>

        <el-row :gutter="15">
          <el-col :span="12">
            <el-form-item label="资产类型" prop="type">
              <el-select
                v-model="assetForm.type"
                @change="changeAssetType"
                class="w-full"
                :disabled="editing"
              >
                <el-option label="服务器" value="server" />
                <el-option label="云服务器" value="cloud" />
                <el-option label="管理面板" value="panel" />
                <el-option label="CDN 主控" value="cdn_master" />
                <el-option label="CDN 节点" value="cdn_node" />
              </el-select>
            </el-form-item>
          </el-col>

          <el-col :span="12">
            <el-form-item label="服务商">
              <el-select v-model="assetForm.provider" class="w-full">
                <el-option label="通用服务器" value="" />
                <el-option label="宝塔" value="bt" />
                <el-option label="1Panel" value="1panel" />
                <el-option label="SKYCDN" value="skycdn" />
              </el-select>
            </el-form-item>
          </el-col>
        </el-row>

        <el-row :gutter="15">
          <el-col :span="15" :xs="24">
            <el-form-item label="主机地址" prop="host">
              <el-input v-model="assetForm.host" placeholder="IP 或域名" />
            </el-form-item>
          </el-col>

          <el-col :span="9" :xs="24">
            <el-form-item label="端口" prop="port" label-width="60px">
              <el-input
                v-model="assetForm.port"
                inputmode="numeric"
                autocomplete="off"
                placeholder="1–65535"
                clearable
                class="w-full"
                @input="portTouched = true"
                @clear="portTouched = true"
              />
            </el-form-item>
          </el-col>
        </el-row>

        <el-form-item label="所属分组">
          <el-select
            v-model="assetForm.group_id"
            clearable
            class="w-full"
            placeholder="未分组"
          >
            <el-option
              v-for="group in groupList"
              :key="group.id"
              :label="group.name"
              :value="group.id"
            >
              <span
                class="group-color-dot"
                :style="{ backgroundColor: group.color }"
              />
              {{ group.name }}
            </el-option>
          </el-select>
        </el-form-item>

        <el-form-item label="标签">
          <el-select
            v-model="assetForm.tags"
            multiple
            filterable
            allow-create
            default-first-option
            class="w-full"
            placeholder="输入标签后回车"
          />
        </el-form-item>

        <el-form-item label="备注">
          <el-input
            v-model="assetForm.description"
            type="textarea"
            :rows="2"
            maxlength="500"
          />
        </el-form-item>

        <el-form-item label="Metadata">
          <el-input
            v-model="metadataText"
            type="textarea"
            :rows="7"
            placeholder="请输入 JSON 配置"
          />
        </el-form-item>

        <el-form-item label="启用状态">
          <el-switch
            v-model="assetEnabled"
            active-text="启用"
            inactive-text="禁用"
          />
        </el-form-item>
      </el-form>

      <template #footer>
        <el-button @click="assetDialog = false">取消</el-button>
        <el-button
          type="primary"
          :loading="saving"
          @click="saveAsset"
        >
          保存
        </el-button>
      </template>
    </el-dialog>

    <el-dialog
      v-model="credentialDialog"
      title="绑定资产凭证"
      :show-close="!saving"
      :close-on-click-modal="!saving"
      :close-on-press-escape="!saving"
      width="480px"
    >
      <div class="credential-tip">
        <el-icon><Lock /></el-icon>
        <span>凭证由服务端加密保存，前端不会获取密文或明文。</span>
      </div>

      <el-form v-loading="loadingCredentials" label-position="top">
        <el-form-item label="选择凭证">
          <el-select
            v-model="selectedCredentialID"
            filterable
            class="w-full"
            :loading="loadingCredentials"
            :disabled="saving || loadingCredentials || !availableCredentials.length"
            placeholder="按名称、类型或用户名查找凭证"
            no-match-text="没有匹配的凭证，请调整搜索内容"
            no-data-text="暂无可绑定的凭证"
          >
            <el-option
              v-for="item in availableCredentials"
              :key="item.id"
              :label="`${item.name}（${item.credential_type} / ${item.username || '无用户名'}）`"
              :value="item.id"
            />
          </el-select>
        </el-form-item>
        <el-alert
          v-if="!loadingCredentials && !availableCredentials.length"
          :title="credentials.length ? '当前凭证已停用、未配置密钥或限定于其他资产' : '暂无可见凭证'"
          :description="auth.hasPermission('credentials.write')
            ? '请前往「凭证保险库」创建凭证。若已有凭证，请联系管理员检查可见范围。'
            : '请联系管理员在「凭证保险库」创建凭证并检查访问权限。'"
          type="info"
          show-icon
          :closable="false"
        />
        <el-alert
          v-if="!loadingCredentials && boundCredentialID && !availableCredentials.some(c => c.id === boundCredentialID)"
          title="原凭证不可选，取消操作不会改变现有绑定。"
          type="warning"
          :closable="false"
        />
      </el-form>

      <template #footer>
        <el-button v-if="boundCredentialID" type="danger" link :disabled="saving || loadingCredentials" @click="unbindCredential">
          解除绑定
        </el-button>
        <el-button @click="credentialDialog = false" :disabled="saving">取消</el-button>
        <el-button
          v-if="!loadingCredentials && !availableCredentials.length"
          type="primary"
          @click="router.push('/credentials')"
        >
          前往凭证保险库
        </el-button>
        <el-button
          v-else
          type="primary"
          :loading="saving"
          :disabled="loadingCredentials || !selectedCredentialID || selectedCredentialID === boundCredentialID"
          @click="bindCredential"
        >
          确认绑定
        </el-button>
      </template>
    </el-dialog>

    <HardeningDialog
      v-if="selectedAsset"
      v-model="hardeningVisible"
      :asset="hardeningAsset"
      @completed="handleHardeningCompleted"
    />

    <HardeningPoliciesDrawer
      v-model="policiesVisible"
      @changed="loadHardeningStatuses"
    />

    <AssetBatchImportDialog
      v-model="batchImportOpen"
      @imported="refreshAfterImport"
    />

    <el-dialog
      v-model="metricsVisible"
      :title="`${metricsAsset?.name || 'Linux 服务器'} · 系统指标`"
      width="720px"
    >
      <template v-if="metricsDetail">
        <div class="metrics-detail-header">
          <div>
            <small>操作系统</small>
            <strong>{{ metricsDetail.os_pretty }}</strong>
          </div>
          <div>
            <small>内核</small>
            <strong>{{ metricsDetail.kernel }}</strong>
          </div>
          <div>
            <small>运行时间</small>
            <strong>{{ metricsDetail.uptime_human }}</strong>
          </div>
        </div>

        <el-divider content-position="left">CPU 与负载</el-divider>
        <el-row :gutter="12">
          <el-col :span="12">
            <div class="metrics-detail-card">
              <small>CPU 使用率</small>
              <strong>{{ metricsDetail.cpu_usage_percent.toFixed(1) }}%</strong>
              <el-progress :percentage="metricsDetail.cpu_usage_percent" :stroke-width="7" />
              <small>{{ metricsDetail.cpu_cores }} 核 CPU</small>
            </div>
          </el-col>
          <el-col :span="12">
            <div class="metrics-detail-card">
              <small>系统负载</small>
              <strong>{{ metricsDetail.load_1m.toFixed(2) }}</strong>
              <div class="load-breakdown">
                1 分钟 / {{ metricsDetail.load_5m.toFixed(2) }} · {{ metricsDetail.load_15m.toFixed(2) }}
              </div>
            </div>
          </el-col>
        </el-row>

        <el-divider content-position="left">内存</el-divider>
        <div class="metrics-detail-card">
          <div class="metrics-detail-row">
            <strong>
              {{ formatMemory(metricsDetail.mem_used_mb) }}
              /
              {{ formatMemory(metricsDetail.mem_total_mb) }}
            </strong>
            <span>{{ metricsDetail.mem_usage_percent.toFixed(1) }}%</span>
          </div>
          <el-progress :percentage="metricsDetail.mem_usage_percent" :stroke-width="8" />
        </div>

        <el-divider content-position="left">硬盘分区</el-divider>
        <el-table :data="metricsDetail.disks" size="small" max-height="220">
          <el-table-column prop="mount" label="挂载点" min-width="150" />
          <el-table-column label="容量" width="150">
            <template #default="{ row }">
              {{ (row as AssetLinuxDisk).used_gb.toFixed(1) }}
              /
              {{ (row as AssetLinuxDisk).total_gb.toFixed(1) }} GB
            </template>
          </el-table-column>
          <el-table-column label="使用率" min-width="160">
            <template #default="{ row }">
              <el-progress :percentage="(row as AssetLinuxDisk).usage_percent" :stroke-width="7" />
            </template>
          </el-table-column>
        </el-table>

        <el-divider content-position="left">实时网络带宽</el-divider>
        <el-row :gutter="12">
          <el-col :span="12">
            <div class="bandwidth-card">
              <span>↓ 下行接收</span>
              <strong>{{ formatBandwidth(metricsDetail.net_rx_mbps) }}</strong>
            </div>
          </el-col>
          <el-col :span="12">
            <div class="bandwidth-card">
              <span>↑ 上行发送</span>
              <strong>{{ formatBandwidth(metricsDetail.net_tx_mbps) }}</strong>
            </div>
          </el-col>
        </el-row>

        <div class="metrics-collected-at">
          最近采集：{{ formatHardeningDate(metricsDetail.collected_at) }}
        </div>
      </template>

      <el-empty v-else description="当前没有可展示的 Linux 系统指标" />
    </el-dialog>

    <el-dialog
      v-model="groupDialogVisible"
      :title="groupEditing ? '编辑资产分组' : '新建资产分组'"
      width="500px"
      append-to-body
    >
      <el-form
        :model="groupForm"
        label-width="90px"
      >
        <el-form-item label="分组名称" required>
          <el-input
            v-model="groupForm.name"
            maxlength="100"
            show-word-limit
            placeholder="例如：生产环境"
          />
        </el-form-item>

        <el-form-item label="分组说明">
          <el-input
            v-model="groupForm.description"
            type="textarea"
            :rows="3"
            placeholder="填写分组用途"
          />
        </el-form-item>

        <el-form-item label="分组颜色">
          <div class="group-color-selector">
            <button
              v-for="color in groupColors"
              :key="color"
              type="button"
              class="group-color-option"
              :class="{ selected: groupForm.color === color }"
              :style="{ backgroundColor: color }"
              @click="groupForm.color = color"
            />

            <el-color-picker
              v-model="groupForm.color"
              color-format="hex"
            />
          </div>
        </el-form-item>

        <el-form-item label="排序">
          <el-input-number
            v-model="groupForm.sort_order"
            :min="0"
            :max="99999"
          />
        </el-form-item>
      </el-form>

      <template #footer>
        <el-button @click="groupDialogVisible = false">
          取消
        </el-button>

        <el-button
          type="primary"
          :loading="groupSaving"
          @click="saveGroup"
        >
          保存分组
        </el-button>
      </template>
    </el-dialog>

    <el-dialog
      v-model="batchGroupDialogVisible"
      title="批量调整资产分组"
      width="480px"
      append-to-body
    >
      <div class="batch-group-description">
        已选择
        <strong>{{ selectedAssetIDs.length }}</strong>
        台资产。
      </div>

      <el-form label-width="90px">
        <el-form-item label="目标分组">
          <el-select
            v-model="targetGroupID"
            class="w-full"
            placeholder="请选择目标分组"
          >
            <el-option
              label="未分组"
              :value="0"
            />

            <el-option
              v-for="group in groupList"
              :key="group.id"
              :label="group.name"
              :value="group.id"
            />
          </el-select>
        </el-form-item>
      </el-form>

      <el-alert
        type="info"
        :closable="false"
        title="批量移动不会修改资产连接配置、凭证、标签或安全加固状态。"
      />

      <template #footer>
        <el-button @click="batchGroupDialogVisible = false">
          取消
        </el-button>

        <el-button
          type="primary"
          :loading="groupSaving"
          @click="submitBatchGroup"
        >
          确认调整
        </el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { useRouter } from 'vue-router'
import { ElMessage, ElMessageBox, type FormInstance, type FormRules } from 'element-plus'
import {
  Search,
  Refresh,
  Plus,
  Platform,
  Monitor,
  Connection,
  Promotion,
  ArrowDown,
  Lock,
  Setting,
  Files,
  FolderOpened,
  MoreFilled
} from '@element-plus/icons-vue'

import { nextAssetPort, parseAssetPort, suggestedAssetPort } from '../utils/assetPort'
import HardeningDialog from '../components/HardeningDialog.vue'
import HardeningPoliciesDrawer from '../components/HardeningPoliciesDrawer.vue'
import AssetBatchImportDialog from '../components/AssetBatchImportDialog.vue'
import { useLatestHardeningJobs } from '../composables/useLatestHardeningJobs'
import {
  type HardeningJob
} from '../api/hardening'

import {
  assetsAPI,
  credentialsAPI,
  type Asset,
  type AssetInput,
  type CredentialMetadata
} from '../api/modules'

import {
  assetGroupsAPI,
  type AssetGroup,
  type AssetGroupListResponse,
  type AssetGroupRequest
} from '../api/assetGroups'

import { useAuthStore } from '../stores/auth'
import { getErrorMessage } from '../api/http'
import {
  assetMetricsAPI,
  isLinuxAssetType,
  isWindowsAssetType,
  formatMemory,
  formatBandwidth,
  formatMetricNumber,
  type AssetLinuxMetrics,
  type AssetLinuxDisk
} from '../api/assets'

const auth = useAuthStore()
const router = useRouter()

const hardeningVisible = ref(false)
const policiesVisible = ref(false)
const selectedAsset = ref<Asset>()
const hardeningStatuses = ref<Record<number, string>>({})
const hardeningTimes = ref<Record<number, string>>({})
const batchImportOpen = ref(false)
const {
  latestByAssetId,
  loadLatest: loadBatchHardening,
  invalidate: invalidateBatchHardening
} = useLatestHardeningJobs()
const metricsVisible = ref(false)
const metricsAsset = ref<Asset>()
const metricsDetail = ref<AssetLinuxMetrics>()

const hardeningAsset = computed(() => {
  const asset = selectedAsset.value
  if (!asset) {
    return {
      id: 0,
      name: '',
      type: 'server',
      host: ''
    }
  }

  const group = typeof asset.metadata?.group === 'string'
    ? asset.metadata.group
    : asset.tags?.[0] || ''

  return {
    id: asset.id,
    name: asset.name,
    type: asset.type,
    host: asset.host,
    port: asset.port,
    group_name: asset.group_name || group,
    metadata: asset.metadata
  }
})

const loading = ref(false)
const saving = ref(false)
const testingID = ref(0)
const healthID = ref(0)

const items = ref<Asset[]>([])
const credentials = ref<CredentialMetadata[]>([])
const total = ref(0)

const page = ref(1)
const pageSize = ref(20)

const filters = reactive({
  keyword: '',
  type: '',
  status: undefined as number | undefined
})

const groupList = ref<AssetGroup[]>([])
const groupTotalCount = ref(0)
const groupUngroupedCount = ref(0)
const selectedGroupID = ref<number | 'ungrouped' | undefined>()
const selectedAssetIDs = ref<number[]>([])
const groupDialogVisible = ref(false)
const batchGroupDialogVisible = ref(false)
const groupEditing = ref(false)
const editingGroupID = ref(0)
const groupSaving = ref(false)
const targetGroupID = ref(0)
const groupForm = reactive<AssetGroupRequest>({
  name: '',
  description: '',
  color: '#3478f6',
  sort_order: 0
})
const groupColors = [
  '#3478f6',
  '#20a879',
  '#a477e8',
  '#e39b38',
  '#e35d6a',
  '#16a6a6',
  '#667085'
]

const assetDialog = ref(false)
const credentialDialog = ref(false)
const editing = ref(false)
const assetFormRef = ref<FormInstance>()

const currentAssetID = ref(0)
const selectedCredentialID = ref<number | null>(null)

const portTouched = ref(false)
let previousType = 'server'

function changeAssetType(): void {
  assetForm.port = nextAssetPort(assetForm.port, previousType, assetForm.type, portTouched.value)
  previousType = assetForm.type
}

const assetForm = reactive<Omit<AssetInput, 'port'> & { port: string }>({
  name: '',
  code: '',
  type: 'server',
  provider: '',
  host: '',
  port: suggestedAssetPort('server'),
  description: '',
  metadata: {},
  tags: [],
  status: 1,
  group_id: null
})

const metadataText = ref('{}')
const assetEnabled = ref(true)

const assetRules: FormRules = {
  port: [
    { required: true, message: '请输入端口', trigger: 'blur' },
    {
      validator: (_rule, value: string, done) => {
        if (parseAssetPort(value) === null) {
          done(new Error('请输入 1–65535 的整数'))
          return
        }
        done()
      },
      trigger: 'blur'
    }
  ],
  name: [
    { required: true, message: '请输入资产名称', trigger: 'blur' }
  ],
  code: [
    { required: true, message: '请输入资产编码', trigger: 'blur' },
    {
      pattern: /^[a-zA-Z0-9_-]+$/,
      message: '编码只能使用字母、数字、下划线和连字符',
      trigger: 'blur'
    }
  ],
  type: [
    { required: true, message: '请选择资产类型', trigger: 'change' }
  ],
  host: [
    { required: true, message: '请输入主机地址', trigger: 'blur' }
  ]
}

function typeName(type: string): string {
  const map: Record<string, string> = {
    server: '服务器',
    cloud: '云服务器',
    panel: '管理面板',
    cdn_master: 'CDN 主控',
    cdn_node: 'CDN 节点'
  }

  return map[type] || type
}

function providerName(provider: string): string {
  const map: Record<string, string> = {
    bt: '宝塔',
    '1panel': '1Panel',
    skycdn: 'SKYCDN'
  }

  return map[provider] || '通用'
}

function typeIcon(type: string) {
  if (type === 'panel') return Connection
  if (type.startsWith('cdn')) return Promotion
  if (type === 'server' || type === 'cloud') return Monitor
  return Platform
}

function typeClass(type: string): string {
  if (type === 'panel') return 'icon-orange'
  if (type.startsWith('cdn')) return 'icon-purple'
  return 'icon-blue'
}

function healthName(status?: string): string {
  if (status === 'healthy' || status === 'online') return '正常'
  if (status === 'unhealthy' || status === 'offline') return '异常'
  return '未知'
}

function healthType(status?: string): 'success' | 'danger' | 'info' {
  if (status === 'healthy' || status === 'online') return 'success'
  if (status === 'unhealthy' || status === 'offline') return 'danger'
  return 'info'
}

async function loadAssets(): Promise<void> {
  loading.value = true
  invalidateBatchHardening()

  try {
    const result = await assetsAPI.list({
      page: page.value,
      page_size: pageSize.value,
      keyword: filters.keyword || undefined,
      type: filters.type || undefined,
      status: filters.status,
      group_id: selectedGroupID.value
    })

    items.value = Array.isArray(result.items) ? result.items : []
    total.value = result.total || 0
    await loadHardeningStatuses()
  } catch (error) {
    ElMessage.error(getErrorMessage(error))
  } finally {
    loading.value = false
  }
}

function isWindowsAsset(asset: Asset): boolean {
  const type = asset.type.toLowerCase()
  const os = String(asset.metadata?.os || asset.metadata?.os_type || '').toLowerCase()
  return type.includes('windows') || type.includes('rdp') || os === 'windows'
}

function isLinuxAsset(asset: Asset): boolean {
  return ['server', 'cloud'].includes(asset.type) && !isWindowsAsset(asset)
}

function isRemoteAsset(asset: Asset): boolean {
  return isLinuxAsset(asset) || isWindowsAsset(asset)
}

function isHardened(asset: Asset): boolean {
  return hardeningStatuses.value[asset.id] === 'confirmed'
}

function hardeningBadgeLabel(asset: Asset): string {
  const status = hardeningStatuses.value[asset.id] || ''
  if (status === 'confirmed') return '已加固'
  if (status === 'staging') return '加固中'
  if (status === 'verifying') return '等待验证'
  if (status === 'rolled_back') return '已回滚'
  if (status === 'failed') return '加固失败'
  if (!isRemoteAsset(asset)) return '不适用'
  return '待首次加固'
}

function hardeningBadgeType(
  asset: Asset
): 'success' | 'warning' | 'danger' | 'info' {
  const status = hardeningStatuses.value[asset.id] || ''
  if (status === 'confirmed') return 'success'
  if (status === 'staging' || status === 'verifying') return 'warning'
  if (status === 'failed' || status === 'rolled_back') return 'danger'
  return 'info'
}

function formatHardeningDate(value?: string): string {
  if (!value) return '—'
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return '—'
  return date.toLocaleString('zh-CN')
}

async function loadHardeningStatuses(): Promise<void> {
  if (!auth.hasPermission('hardening.read') || !auth.hasPermission('assets.read')) return

  const remoteAssets = items.value.filter(isRemoteAsset)
  await loadBatchHardening(remoteAssets.map(asset => asset.id))
  const nextStatuses: Record<number, string> = {}
  const nextTimes: Record<number, string> = {}
  for (const asset of remoteAssets) {
    const latest = latestByAssetId.value[asset.id]
    if (!latest) continue
    nextStatuses[asset.id] = latest.status
    nextTimes[asset.id] = latest.updated_at || latest.created_at
  }
  hardeningStatuses.value = nextStatuses
  hardeningTimes.value = nextTimes
}

async function refreshAfterImport(): Promise<void> {
  await Promise.all([loadAssets(), loadGroups()])
}

function openTerminal(asset: Asset): void {
  void router.push(`/assets/${asset.id}/terminal`)
}

function openFiles(asset: Asset): void {
  void router.push(`/assets/${asset.id}/files`)
}

function openRDP(asset: Asset, mode: string): void {
  void router.push({
    path: `/assets/${asset.id}/rdp`,
    query: { relayMode: mode }
  })
}

function openHardening(asset: Asset): void {
  if (!auth.hasPermission('hardening.execute')) {
    ElMessage.error('没有安全加固执行权限')
    return
  }

  selectedAsset.value = asset
  hardeningVisible.value = true
}

async function handleHardeningCompleted(job: HardeningJob): Promise<void> {
  hardeningStatuses.value = {
    ...hardeningStatuses.value,
    [job.asset_id]: job.status
  }
  await loadAssets()
}

function resetFilters(): void {
  filters.keyword = ''
  filters.type = ''
  filters.status = undefined
  page.value = 1
  void loadAssets()
}

function resetForm(): void {
  portTouched.value = false
  previousType = 'server'
  Object.assign(assetForm, {
    name: '',
    code: '',
    type: 'server',
    provider: '',
    host: '',
    port: suggestedAssetPort('server'),
    description: '',
    metadata: {},
    tags: [],
    status: 1,
    group_id: null
  })

  metadataText.value = '{}'
  assetEnabled.value = true
}

function openCreate(): void {
  editing.value = false
  resetForm()
  assetDialog.value = true
}

function openEdit(row: Asset): void {
  portTouched.value = false
  previousType = row.type
  editing.value = true

  Object.assign(assetForm, {
    name: row.name,
    code: row.code,
    type: row.type,
    provider: row.provider,
    host: row.host,
    port: row.port == null ? suggestedAssetPort(row.type) : String(row.port),
    description: row.description || '',
    metadata: row.metadata || {},
    tags: [...(row.tags || [])],
    status: row.status,
    group_id: row.group_id ?? null
  })

  metadataText.value = JSON.stringify(row.metadata || {}, null, 2)
  assetEnabled.value = row.status === 1
  currentAssetID.value = row.id

  assetDialog.value = true
}

async function saveAsset(): Promise<void> {
  if (!assetFormRef.value) return

  const valid = await assetFormRef.value.validate().catch(() => false)
  if (!valid) return

  let metadata: Record<string, unknown>

  try {
    const parsed: unknown = JSON.parse(metadataText.value || '{}')

    if (
      typeof parsed !== 'object' ||
      parsed === null ||
      Array.isArray(parsed)
    ) {
      throw new Error('Metadata 必须是 JSON 对象')
    }

    metadata = parsed as Record<string, unknown>
  } catch (error) {
    ElMessage.error(
      error instanceof Error ? error.message : 'Metadata JSON 格式错误'
    )
    return
  }

  const port = parseAssetPort(assetForm.port)
  if (port === null) {
    ElMessage.warning('请输入 1–65535 的整数端口')
    return
  }

  const payload: AssetInput = {
    ...assetForm,
    port,
    name: assetForm.name.trim(),
    code: assetForm.code.trim(),
    host: assetForm.host.trim(),
    metadata,
    status: assetEnabled.value ? 1 : 0,
    group_id: assetForm.group_id ?? null
  }

  saving.value = true

  try {
    if (editing.value) {
      await assetsAPI.update(currentAssetID.value, payload)
      ElMessage.success('资产更新成功')
    } else {
      await assetsAPI.create(payload)
      ElMessage.success('资产创建成功')
    }

    assetDialog.value = false
    await Promise.all([loadAssets(), loadGroups()])
  } catch (error) {
    ElMessage.error(getErrorMessage(error))
  } finally {
    saving.value = false
  }
}

function showMetrics(asset: Asset): void {
  if (!isLinuxAssetType(asset.type, asset.metadata)) {
    return
  }

  metricsAsset.value = asset
  metricsDetail.value = asset.last_metrics || undefined
  metricsVisible.value = true
}

async function testAsset(row: Asset): Promise<void> {
  testingID.value = row.id

  try {
    const result = await assetMetricsAPI.healthCheck(row.id)

    row.last_health_status = result.success || result.online ? 'healthy' : 'unhealthy'

    if (isLinuxAssetType(row.type, row.metadata)) {
      if (result.linux_metrics) {
        row.last_metrics = result.linux_metrics
        row.last_metrics_at = result.metrics_collected_at || result.linux_metrics.collected_at
        row.metrics_error = ''
      } else {
        row.metrics_error = result.metrics_error || '本次未取得 Linux 系统指标'
      }
    } else {
      row.last_metrics = null
      row.metrics_error = ''
    }

    ElMessage({
      type: result.success || result.online ? 'success' : 'warning',
      message: result.message || (
        result.success || result.online
          ? `探测成功，RTT ${result.latency_ms} ms`
          : '资产连接失败'
      )
    })
  } catch (error) {
    ElMessage.error(getErrorMessage(error))
  } finally {
    testingID.value = 0
  }
}

async function checkHealth(row: Asset): Promise<void> {
  healthID.value = row.id

  try {
    const result = await assetsAPI.health(row.id)

    ElMessage.info(`资产健康状态：${result.status || '未知'}`)
    await loadAssets()
  } catch (error) {
    ElMessage.error(getErrorMessage(error))
  } finally {
    healthID.value = 0
  }
}

const loadingCredentials = ref(false)
const credentialAssetID = ref(0)
const boundCredentialID = ref<number | null>(null)
const availableCredentials = computed(() => credentials.value.filter(item =>
  item.status === 1 && item.secret_configured !== false &&
  (item.asset_id == null || item.asset_id === credentialAssetID.value)
))
let credentialRequest = 0

async function openCredential(row: Asset): Promise<void> {
  const request = ++credentialRequest
  credentialAssetID.value = row.id
  boundCredentialID.value = row.credential_id ?? null
  selectedCredentialID.value = null
  credentials.value = []
  loadingCredentials.value = true
  credentialDialog.value = true

  try {
    const data = await credentialsAPI.list()
    if (request !== credentialRequest) return
    credentials.value = data
    if (availableCredentials.value.some(item => item.id === boundCredentialID.value)) {
      selectedCredentialID.value = boundCredentialID.value
    }
  } catch (error) {
    if (request !== credentialRequest) return
    credentialDialog.value = false
    ElMessage.error(getErrorMessage(error))
  } finally {
    if (request === credentialRequest) loadingCredentials.value = false
  }
}

async function bindCredential(): Promise<void> {
  const id = selectedCredentialID.value
  if (!id || id === boundCredentialID.value || !availableCredentials.value.some(c => c.id === id)) return
  await saveCredentialBinding(id)
}

async function unbindCredential(): Promise<void> {
  if (!boundCredentialID.value) return
  const assetID = credentialAssetID.value
  try {
    await ElMessageBox.confirm('解除后该资产将无法使用此凭证连接，确定继续吗？', '解除凭证绑定', {
      confirmButtonText: '确认解除', cancelButtonText: '取消', type: 'warning'
    })
  } catch {
    return
  }
  if (credentialDialog.value && assetID === credentialAssetID.value) await saveCredentialBinding(null)
}

async function saveCredentialBinding(id: number | null): Promise<void> {
  if (saving.value || loadingCredentials.value) return
  saving.value = true
  try {
    await assetsAPI.bindCredential(credentialAssetID.value, id)
    ElMessage.success(id === null ? '已解除凭证绑定' : '凭证绑定成功')
    credentialDialog.value = false
    await loadAssets()
  } catch (error) {
    ElMessage.error(getErrorMessage(error))
  } finally {
    saving.value = false
  }
}

async function deleteAsset(row: Asset): Promise<void> {
  try {
    await ElMessageBox.confirm(
      `确定删除资产「${row.name}」吗？该操作不可撤销。`,
      '删除资产',
      {
        type: 'warning',
        confirmButtonText: '确认删除',
        cancelButtonText: '取消'
      }
    )

    await assetsAPI.delete(row.id)
    ElMessage.success('资产已删除')

    await Promise.all([loadAssets(), loadGroups()])
  } catch {
    return
  }
}

function handleAction(command: string, row: Asset): void {
  if (command === 'edit') {
    openEdit(row)
  } else if (command === 'delete') {
    void deleteAsset(row)
  } else if (command === 'credential') {
    void openCredential(row)
  }
}

async function loadGroups(): Promise<void> {
  try {
    const result: AssetGroupListResponse = await assetGroupsAPI.list()
    groupList.value = result.groups || []
    groupTotalCount.value = result.total_count || 0
    groupUngroupedCount.value = result.ungrouped_count || 0
  } catch (error) {
    ElMessage.error(getErrorMessage(error))
  }
}

function selectAssetGroup(groupID: number | 'ungrouped' | undefined): void {
  selectedGroupID.value = groupID
  page.value = 1
  selectedAssetIDs.value = []
  void loadAssets()
}

function handleAssetSelection(rows: Asset[]): void {
  selectedAssetIDs.value = rows.map(row => row.id)
}

function getGroupColor(groupID: number): string {
  return groupList.value.find(group => group.id === groupID)?.color || '#98a2b3'
}

function getGroupName(groupID: number): string {
  return groupList.value.find(group => group.id === groupID)?.name || '未知分组'
}

function resetGroupForm(): void {
  Object.assign(groupForm, {
    name: '',
    description: '',
    color: '#3478f6',
    sort_order: groupList.value.length
  })
}

function openCreateGroup(): void {
  groupEditing.value = false
  editingGroupID.value = 0
  resetGroupForm()
  groupDialogVisible.value = true
}

function openEditGroup(group: AssetGroup): void {
  groupEditing.value = true
  editingGroupID.value = group.id
  Object.assign(groupForm, {
    name: group.name,
    description: group.description,
    color: group.color,
    sort_order: group.sort_order
  })
  groupDialogVisible.value = true
}

async function saveGroup(): Promise<void> {
  const name = groupForm.name.trim()
  if (!name) {
    ElMessage.warning('请输入分组名称')
    return
  }
  if ([...name].length > 100) {
    ElMessage.warning('分组名称不能超过 100 个字符')
    return
  }

  groupSaving.value = true
  try {
    const payload: AssetGroupRequest = { ...groupForm, name }
    if (groupEditing.value) {
      await assetGroupsAPI.update(editingGroupID.value, payload)
    } else {
      await assetGroupsAPI.create(payload)
    }
    ElMessage.success('分组保存成功')
    groupDialogVisible.value = false
    await Promise.all([loadGroups(), loadAssets()])
  } catch (error) {
    ElMessage.error(getErrorMessage(error))
  } finally {
    groupSaving.value = false
  }
}

async function deleteGroup(group: AssetGroup): Promise<void> {
  try {
    await ElMessageBox.confirm(
      `确定删除「${group.name}」吗？该分组内的 ${group.asset_count} 台资产不会被删除，只会自动移入未分组。`,
      '删除资产分组',
      {
        type: 'warning',
        confirmButtonText: '确认删除分组',
        cancelButtonText: '取消'
      }
    )

    await assetGroupsAPI.delete(group.id)

    if (selectedGroupID.value === group.id) {
      selectedGroupID.value = 'ungrouped'
    }

    ElMessage.success(`分组已删除，${group.asset_count} 台资产已移入未分组`)
    selectedAssetIDs.value = []
    await Promise.all([loadGroups(), loadAssets()])
  } catch (error) {
    if (error !== 'cancel') {
      ElMessage.error(getErrorMessage(error))
    }
  }
}

function handleGroupCommand(command: string, group: AssetGroup): void {
  if (command === 'edit') {
    openEditGroup(group)
  }
  if (command === 'delete') {
    void deleteGroup(group)
  }
}

function openBatchGroup(): void {
  if (selectedAssetIDs.value.length === 0) {
    ElMessage.warning('请先选择资产')
    return
  }
  targetGroupID.value = 0
  batchGroupDialogVisible.value = true
}

async function submitBatchGroup(): Promise<void> {
  if (selectedAssetIDs.value.length === 0) {
    ElMessage.warning('请选择需要调整的资产')
    return
  }

  groupSaving.value = true
  try {
    const result = await assetGroupsAPI.batchMove({
      asset_ids: [...selectedAssetIDs.value],
      group_id: targetGroupID.value > 0 ? targetGroupID.value : null
    })
    ElMessage.success(`成功调整 ${result.updated_count} 台资产的分组`)
    batchGroupDialogVisible.value = false
    selectedAssetIDs.value = []
    await Promise.all([loadGroups(), loadAssets()])
  } catch (error) {
    ElMessage.error(getErrorMessage(error))
  } finally {
    groupSaving.value = false
  }
}

onMounted(async () => {
  await Promise.all([
    loadGroups(),
    loadAssets()
  ])
})
</script>

<style scoped>
.filter-card,
.table-card {
  margin-bottom: 16px;
  border-color: #e9edf4;
  border-radius: 9px;
}

.toolbar {
  margin: 0;
}

.table-heading {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-bottom: 16px;
}

.table-heading > div {
  display: flex;
  align-items: center;
  gap: 13px;
}

.table-heading strong {
  color: #344054;
  font-size: 14px;
}

.table-heading span {
  color: #9aa4b3;
  font-size: 11px;
}

.asset-info {
  display: flex;
  align-items: center;
  gap: 11px;
}

.asset-info > div:last-child {
  display: flex;
  flex-direction: column;
  gap: 5px;
}

.asset-info strong {
  color: #344054;
  font-size: 12px;
}

.asset-info small {
  color: #9aa4b3;
  font-size: 10px;
}

.asset-avatar {
  display: grid;
  width: 35px;
  height: 35px;
  flex: 0 0 35px;
  place-items: center;
  border-radius: 8px;
}

.icon-blue {
  color: #3867ed;
  background: #edf2ff;
}

.icon-orange {
  color: #df9639;
  background: #fff5e8;
}

.icon-purple {
  color: #8960d9;
  background: #f3edff;
}

.header-actions {
  display: flex;
  gap: 9px;
}

.hardening-status {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: 5px;
}

.hardening-status small {
  color: #9ba5b4;
  font-size: 11px;
}

.metrics-summary {
  display: flex;
  flex-direction: column;
  gap: 5px;
  padding: 4px 0;
  cursor: pointer;
}

.metric-summary-line {
  display: flex;
  justify-content: space-between;
  gap: 8px;
  font-size: 10px;
}

.metric-summary-line span {
  color: #929eae;
}

.metric-summary-line strong {
  color: #344054;
  font-size: 10px;
  font-weight: 600;
}

.metrics-unavailable {
  color: #a0a9b6;
  font-size: 10px;
}

.metrics-popover {
  display: flex;
  flex-direction: column;
  gap: 6px;
  font-size: 12px;
}

.metrics-detail-header {
  display: grid;
  grid-template-columns: repeat(3, 1fr);
  gap: 12px;
  padding: 15px;
  border-radius: 8px;
  background: #f6f8fc;
}

.metrics-detail-header > div {
  display: flex;
  flex-direction: column;
  gap: 7px;
}

.metrics-detail-header small,
.metrics-detail-card > small {
  color: #929eae;
  font-size: 10px;
}

.metrics-detail-header strong {
  color: #344054;
  font-size: 12px;
  overflow-wrap: anywhere;
}

.metrics-detail-card {
  padding: 14px;
  border: 1px solid #e9edf3;
  border-radius: 8px;
}

.metrics-detail-card > strong {
  display: block;
  margin: 10px 0;
  color: #344054;
  font-size: 23px;
}

.metrics-detail-row {
  display: flex;
  justify-content: space-between;
  margin-bottom: 12px;
  font-size: 12px;
}

.load-breakdown {
  margin-top: 8px;
  color: #929eae;
  font-size: 10px;
}

.bandwidth-card {
  display: flex;
  flex-direction: column;
  gap: 10px;
  padding: 15px;
  border-radius: 8px;
  background: #f6f8fc;
}

.bandwidth-card span {
  color: #929eae;
  font-size: 10px;
}

.bandwidth-card strong {
  color: #20a879;
  font-size: 20px;
}

.metrics-collected-at {
  margin-top: 16px;
  color: #9aa4b3;
  font-size: 10px;
  text-align: right;
}

.action-group {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 4px;
}

.table-pagination {
  display: flex;
  justify-content: flex-end;
  margin-top: 20px;
}

.credential-tip {
  display: flex;
  align-items: center;
  gap: 9px;
  margin-bottom: 23px;
  padding: 13px;
  border-radius: 7px;
  background: #f0f5ff;
  color: #5374b8;
  font-size: 12px;
}

.asset-management-layout {
  display: grid;
  grid-template-columns: 220px minmax(0, 1fr);
  gap: 14px;
  align-items: start;
}

.asset-group-sidebar {
  position: sticky;
  top: 15px;
  min-width: 0;
  padding: 15px 11px;
  border: 1px solid #e8edf4;
  border-radius: 9px;
  background: #fff;
}

.group-sidebar-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-bottom: 13px;
  padding: 0 5px;
}

.group-sidebar-header strong {
  color: #344054;
  font-size: 12px;
}

.group-nav-item {
  display: flex;
  width: 100%;
  height: 39px;
  align-items: center;
  justify-content: space-between;
  padding: 0 10px;
  border: 0;
  border-radius: 7px;
  background: transparent;
  color: #596579;
  cursor: pointer;
  text-align: left;
  font-size: 11px;
  transition: background 0.15s ease;
}

.group-nav-item:hover,
.group-nav-item.active {
  background: #edf3ff;
  color: #3973e8;
}

.group-nav-icon {
  display: flex;
  align-items: center;
  gap: 9px;
}

.group-count {
  color: #9aa4b3;
  font-size: 10px;
  font-variant-numeric: tabular-nums;
}

.custom-group-heading {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 0 8px 10px;
  color: #9aa4b3;
  font-size: 10px;
}

.custom-group-list {
  display: flex;
  flex-direction: column;
  gap: 3px;
}

.custom-group-item {
  display: flex;
  align-items: center;
  border-radius: 7px;
}

.custom-group-item.active {
  background: #edf3ff;
}

.group-select-button {
  display: flex;
  min-width: 0;
  height: 36px;
  flex: 1;
  align-items: center;
  gap: 8px;
  padding: 0 9px;
  border: 0;
  background: transparent;
  color: #596579;
  cursor: pointer;
  text-align: left;
}

.group-color-dot {
  display: inline-block;
  width: 9px;
  height: 9px;
  flex-shrink: 0;
  border-radius: 50%;
}

.group-name {
  overflow: hidden;
  flex: 1;
  font-size: 10px;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.group-more-button {
  flex-shrink: 0;
  color: #9aa4b3;
}

.group-more-button:hover {
  color: #3973e8;
}

.asset-list-content {
  min-width: 0;
}

.batch-group-toolbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  margin-bottom: 14px;
  padding: 11px 14px;
  border: 1px solid #dce7ff;
  border-radius: 8px;
  background: #f5f8ff;
  color: #65738b;
  font-size: 11px;
}

.batch-group-toolbar strong {
  color: #3973e8;
  font-size: 16px;
}

.batch-group-actions {
  display: flex;
  align-items: center;
  gap: 8px;
}

.ungrouped-label {
  color: #a0a9b6;
  font-size: 10px;
}

.group-color-selector {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 9px;
}

.group-color-option {
  width: 23px;
  height: 23px;
  border: 2px solid transparent;
  border-radius: 50%;
  cursor: pointer;
}

.group-color-option.selected {
  outline: 2px solid #344054;
  outline-offset: 3px;
}

.batch-group-description {
  margin-bottom: 18px;
  color: #758197;
  font-size: 12px;
}

.batch-group-description strong {
  color: #3973e8;
  font-size: 18px;
}

@media (max-width: 900px) {
  .asset-management-layout {
    grid-template-columns: 175px minmax(0, 1fr);
    gap: 9px;
  }
}

@media (max-width: 680px) {
  .asset-management-layout {
    grid-template-columns: minmax(0, 1fr);
  }

  .asset-group-sidebar {
    position: static;
  }

  .custom-group-list {
    display: grid;
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }

  .batch-group-toolbar {
    align-items: flex-start;
    flex-direction: column;
  }

  .batch-group-actions {
    width: 100%;
  }
}

@media (max-width: 768px) {
  .toolbar > .el-input,
  .toolbar > .el-select {
    width: 100% !important;
  }

  .action-group {
    flex-wrap: wrap;
  }
}
</style>
