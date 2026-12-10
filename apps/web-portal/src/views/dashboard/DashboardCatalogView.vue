<script setup lang="ts">
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { Building2, Download, Mail, Pencil, Plus, Trash2, Upload, Users } from 'lucide-vue-next'
import { extractApiErrorCode, extractApiErrorMessage } from '@/api/client'
import { eventsApi } from '@/api/services'
import BaseModal from '@/components/BaseModal.vue'
import StatusBadge from '@/components/StatusBadge.vue'
import { useAuthStore } from '@/stores/auth'
import type {
  EventItem,
  Exhibitor,
  ExhibitorImportResult,
  ExhibitorInvitee,
  ExhibitorStaff,
  ExhibitorStatus,
  Product,
  ProductAttributeValue,
} from '@/types/api'
import { formatAttributeValue } from '@/utils/format'

interface AttributeRow {
  id: string
  key: string
  value: string
}

const auth = useAuthStore()

const events = ref<EventItem[]>([])
const selectedEventSlug = ref('')
const exhibitors = ref<Exhibitor[]>([])
const products = ref<Product[]>([])
const loading = ref(true)
const errorMessage = ref<string | null>(null)
const feedbackMessage = ref<string | null>(null)

const selectedEvent = computed(
  () => events.value.find((e) => e.slug === selectedEventSlug.value) ?? null,
)

const exhibitorMap = computed(() => {
  const m = new Map<string, Exhibitor>()
  for (const ex of exhibitors.value) {
    m.set(ex.id, ex)
  }
  return m
})

// Add Exhibitor Modal
const showExhibitorModal = ref(false)
const savingExhibitor = ref(false)
const exhibitorForm = reactive({
  company_name: '',
  booth_number: '',
  website: '',
  description: '',
  owner_user_id: '',
  status: 'approved' as ExhibitorStatus,
  staff_quota: 5,
  invitee_quota: 10,
})

// Bulk CSV Import Modal
const showImportModal = ref(false)
const importFile = ref<File | null>(null)
const importFileInputRef = ref<HTMLInputElement | null>(null)
const importingCsv = ref(false)
const importError = ref<string | null>(null)
const importResult = ref<ExhibitorImportResult | null>(null)

function openImportModal(): void {
  importFile.value = null
  importError.value = null
  importResult.value = null
  if (importFileInputRef.value) {
    importFileInputRef.value.value = ''
  }
  showImportModal.value = true
}

function handleCsvFileChange(event: Event): void {
  const input = event.target as HTMLInputElement | null
  importFile.value = input?.files?.[0] ?? null
  importError.value = null
}

function downloadSampleCsv(): void {
  const rows = [
    'company_name,email,booth_number,staff_quota,invitee_quota,description',
    'Nova Robotics,exhibitor@novarobotics.example.com,A12,8,20,Autonomous industrial robots',
    'Helios Photonics,booth@heliosphotonics.example.com,B04,5,10,Precision optical sensors',
  ]
  const blob = new Blob([rows.join('\n') + '\n'], { type: 'text/csv;charset=utf-8;' })
  const url = URL.createObjectURL(blob)
  const link = document.createElement('a')
  link.href = url
  link.download = 'exhibitors-sample.csv'
  document.body.appendChild(link)
  link.click()
  link.remove()
  URL.revokeObjectURL(url)
}

async function handleImportCsv(): Promise<void> {
  if (!selectedEvent.value || !importFile.value) {
    importError.value = 'Please choose a .csv file to upload.'
    return
  }

  importingCsv.value = true
  importError.value = null
  importResult.value = null
  try {
    const result = await eventsApi.importExhibitorsCsv(selectedEvent.value.id, importFile.value)
    importResult.value = result
    if (result.created > 0) {
      await loadEventCatalog()
    }
  } catch (err) {
    importError.value = extractApiErrorMessage(err, 'Failed to import exhibitors CSV.')
  } finally {
    importingCsv.value = false
  }
}

// Staff & Invitees + Quotas Modal
const showPassesModal = ref(false)
const activeExhibitor = ref<Exhibitor | null>(null)
const passesTab = ref<'staff' | 'invitees'>('staff')
const loadingPasses = ref(false)
const passesError = ref<string | null>(null)
const passesNotice = ref<string | null>(null)
const staffList = ref<ExhibitorStaff[]>([])
const inviteeList = ref<ExhibitorInvitee[]>([])
const savingQuotas = ref(false)
const quotaForm = reactive({
  staff_quota: 5,
  invitee_quota: 10,
})
const addingStaff = ref(false)
const staffForm = reactive({
  name: '',
  email: '',
  title: '',
})
const addingInvitee = ref(false)
const inviteeForm = reactive({
  name: '',
  email: '',
  company: '',
  title: '',
})

const staffQuotaReached = computed(() => {
  if (!activeExhibitor.value) return false
  return activeExhibitor.value.staff_count >= activeExhibitor.value.staff_quota
})

const inviteeQuotaReached = computed(() => {
  if (!activeExhibitor.value) return false
  return activeExhibitor.value.invitee_count >= activeExhibitor.value.invitee_quota
})

function canManageExhibitorPasses(ex: Exhibitor): boolean {
  if (auth.canManageEvents) return true
  return auth.role === 'exhibitor' && ex.owner_user_id === auth.user?.id
}

function syncExhibitorRecord(updated: Exhibitor): void {
  exhibitors.value = exhibitors.value.map((ex) => (ex.id === updated.id ? updated : ex))
  if (activeExhibitor.value?.id === updated.id) {
    activeExhibitor.value = updated
  }
}

async function openPassesModal(ex: Exhibitor, initialTab: 'staff' | 'invitees' = 'staff'): Promise<void> {
  activeExhibitor.value = ex
  passesTab.value = initialTab
  passesError.value = null
  passesNotice.value = null
  quotaForm.staff_quota = ex.staff_quota
  quotaForm.invitee_quota = ex.invitee_quota
  staffForm.name = ''
  staffForm.email = ''
  staffForm.title = ''
  inviteeForm.name = ''
  inviteeForm.email = ''
  inviteeForm.company = ''
  inviteeForm.title = ''
  showPassesModal.value = true

  loadingPasses.value = true
  try {
    const [loadedStaff, loadedInvitees] = await Promise.all([
      eventsApi.listExhibitorStaff(ex.id),
      eventsApi.listExhibitorInvitees(ex.id),
    ])
    staffList.value = loadedStaff
    inviteeList.value = loadedInvitees
    syncExhibitorRecord({
      ...ex,
      staff_count: loadedStaff.length,
      invitee_count: loadedInvitees.length,
    })
  } catch (err) {
    passesError.value = extractApiErrorMessage(err, 'Failed to load staff and invitees.')
  } finally {
    loadingPasses.value = false
  }
}

async function handleSaveQuotas(): Promise<void> {
  if (!activeExhibitor.value) return
  savingQuotas.value = true
  passesError.value = null
  passesNotice.value = null
  try {
    const staffQuota = Math.max(0, Math.floor(Number(quotaForm.staff_quota) || 0))
    const inviteeQuota = Math.max(0, Math.floor(Number(quotaForm.invitee_quota) || 0))
    const updated = await eventsApi.updateExhibitorQuotas(activeExhibitor.value.id, {
      staff_quota: staffQuota,
      invitee_quota: inviteeQuota,
    })
    syncExhibitorRecord(updated)
    quotaForm.staff_quota = updated.staff_quota
    quotaForm.invitee_quota = updated.invitee_quota
    passesNotice.value = `Updated quotas to ${updated.staff_quota} staff and ${updated.invitee_quota} invitees.`
  } catch (err) {
    passesError.value = extractApiErrorMessage(err, 'Failed to update exhibitor quotas.')
  } finally {
    savingQuotas.value = false
  }
}

function formatPassError(err: unknown, fallback: string): string {
  const code = extractApiErrorCode(err)
  switch (code) {
    case 'staff_quota_exceeded':
      return 'Staff quota reached. Increase staff quota before adding more members.'
    case 'invitee_quota_exceeded':
      return 'Invitee quota reached. Increase invitee quota before inviting more guests.'
    case 'duplicate_staff_email':
      return 'This email is already registered as staff for this exhibitor.'
    case 'duplicate_invitee_email':
      return 'This email has already been invited by this exhibitor.'
    default:
      return extractApiErrorMessage(err, fallback)
  }
}

async function handleAddStaff(): Promise<void> {
  if (!activeExhibitor.value || staffQuotaReached.value) return
  addingStaff.value = true
  passesError.value = null
  passesNotice.value = null
  try {
    const created = await eventsApi.addExhibitorStaff(activeExhibitor.value.id, {
      name: staffForm.name.trim(),
      email: staffForm.email.trim(),
      title: staffForm.title.trim() || null,
    })
    staffList.value = [created, ...staffList.value]
    syncExhibitorRecord({
      ...activeExhibitor.value,
      staff_count: staffList.value.length,
    })
    staffForm.name = ''
    staffForm.email = ''
    staffForm.title = ''
    passesNotice.value = `Added ${created.name}. Exhibitor staff QR pass will be emailed automatically.`
  } catch (err) {
    passesError.value = formatPassError(err, 'Failed to add staff member.')
  } finally {
    addingStaff.value = false
  }
}

async function handleAddInvitee(): Promise<void> {
  if (!activeExhibitor.value || inviteeQuotaReached.value) return
  addingInvitee.value = true
  passesError.value = null
  passesNotice.value = null
  try {
    const created = await eventsApi.addExhibitorInvitee(activeExhibitor.value.id, {
      name: inviteeForm.name.trim(),
      email: inviteeForm.email.trim(),
      company: inviteeForm.company.trim() || null,
      title: inviteeForm.title.trim() || null,
    })
    inviteeList.value = [created, ...inviteeList.value]
    syncExhibitorRecord({
      ...activeExhibitor.value,
      invitee_count: inviteeList.value.length,
    })
    inviteeForm.name = ''
    inviteeForm.email = ''
    inviteeForm.company = ''
    inviteeForm.title = ''
    passesNotice.value = `Invited ${created.name}. Official QR invitation will be emailed automatically.`
  } catch (err) {
    passesError.value = formatPassError(err, 'Failed to send invitation.')
  } finally {
    addingInvitee.value = false
  }
}

// Add / Edit Product Modal (with dynamic attributes builder)
const showProductModal = ref(false)
const editingProduct = ref<Product | null>(null)
const savingProduct = ref(false)
const productForm = reactive({
  exhibitor_id: '',
  name: '',
  sku: '',
  category: '',
  description: '',
  is_active: true,
})
const attributeRows = ref<AttributeRow[]>([])

function addAttributeRow(key = '', value = ''): void {
  attributeRows.value.push({ id: crypto.randomUUID(), key, value })
}

function removeAttributeRow(id: string): void {
  attributeRows.value = attributeRows.value.filter((row) => row.id !== id)
}

function parseAttributeInput(raw: string): ProductAttributeValue {
  const trimmed = raw.trim()
  if (trimmed === 'true') return true
  if (trimmed === 'false') return false
  if (/^-?\d+(\.\d+)?$/.test(trimmed)) return Number(trimmed)
  if ((trimmed.startsWith('[') && trimmed.endsWith(']')) || (trimmed.startsWith('{') && trimmed.endsWith('}'))) {
    try {
      return JSON.parse(trimmed) as ProductAttributeValue
    } catch {
      return trimmed
    }
  }
  return trimmed
}

function buildAttributesObject(): Record<string, ProductAttributeValue> {
  const result: Record<string, ProductAttributeValue> = {}
  for (const row of attributeRows.value) {
    const key = row.key.trim()
    if (key) {
      result[key] = parseAttributeInput(row.value)
    }
  }
  return result
}

async function loadEvents(): Promise<void> {
  loading.value = true
  errorMessage.value = null
  try {
    events.value = await eventsApi.listPublished(50)
    const first = events.value[0]
    if (first && !selectedEventSlug.value) {
      selectedEventSlug.value = first.slug
    }
  } catch (err) {
    errorMessage.value = extractApiErrorMessage(err, 'Failed to load events.')
  } finally {
    loading.value = false
  }
}

async function loadEventCatalog(): Promise<void> {
  if (!selectedEventSlug.value) {
    exhibitors.value = []
    products.value = []
    return
  }
  loading.value = true
  errorMessage.value = null
  try {
    const [loadedExhibitors, loadedProducts] = await Promise.all([
      eventsApi.listApprovedExhibitors(selectedEventSlug.value),
      eventsApi.listProducts(selectedEventSlug.value),
    ])
    exhibitors.value = loadedExhibitors
    products.value = loadedProducts
  } catch (err) {
    errorMessage.value = extractApiErrorMessage(err, 'Failed to load exhibitors and products.')
  } finally {
    loading.value = false
  }
}

async function handleCreateExhibitor(): Promise<void> {
  if (!selectedEvent.value) return
  savingExhibitor.value = true
  errorMessage.value = null
  feedbackMessage.value = null
  try {
    const created = await eventsApi.createExhibitor(selectedEvent.value.id, {
      company_name: exhibitorForm.company_name.trim(),
      booth_number: exhibitorForm.booth_number.trim() || null,
      website: exhibitorForm.website.trim() || null,
      description: exhibitorForm.description.trim() || null,
      owner_user_id: exhibitorForm.owner_user_id.trim() || null,
      status: exhibitorForm.status,
      staff_quota: Math.max(0, Math.floor(Number(exhibitorForm.staff_quota) || 0)),
      invitee_quota: Math.max(0, Math.floor(Number(exhibitorForm.invitee_quota) || 0)),
    })
    exhibitors.value = [created, ...exhibitors.value]
    showExhibitorModal.value = false
    exhibitorForm.company_name = ''
    exhibitorForm.booth_number = ''
    exhibitorForm.website = ''
    exhibitorForm.description = ''
    exhibitorForm.owner_user_id = ''
    exhibitorForm.staff_quota = 5
    exhibitorForm.invitee_quota = 10
    feedbackMessage.value = `Exhibitor "${created.company_name}" added.`
  } catch (err) {
    errorMessage.value = extractApiErrorMessage(err, 'Failed to create exhibitor.')
  } finally {
    savingExhibitor.value = false
  }
}

function openCreateProductModal(): void {
  editingProduct.value = null
  productForm.exhibitor_id = exhibitors.value[0]?.id ?? ''
  productForm.name = ''
  productForm.sku = ''
  productForm.category = ''
  productForm.description = ''
  productForm.is_active = true
  attributeRows.value = [{ id: crypto.randomUUID(), key: '', value: '' }]
  showProductModal.value = true
}

function openEditProductModal(product: Product): void {
  editingProduct.value = product
  productForm.exhibitor_id = product.exhibitor_id
  productForm.name = product.name
  productForm.sku = product.sku ?? ''
  productForm.category = product.category
  productForm.description = product.description ?? ''
  productForm.is_active = product.is_active
  attributeRows.value = Object.entries(product.attributes).map(([key, val]) => ({
    id: crypto.randomUUID(),
    key,
    value: typeof val === 'object' && val !== null ? JSON.stringify(val) : String(val ?? ''),
  }))
  if (attributeRows.value.length === 0) {
    addAttributeRow()
  }
  showProductModal.value = true
}

async function handleSaveProduct(): Promise<void> {
  if (!productForm.exhibitor_id) {
    errorMessage.value = 'Please select an exhibitor first.'
    return
  }
  savingProduct.value = true
  errorMessage.value = null
  feedbackMessage.value = null

  const payload = {
    name: productForm.name.trim(),
    sku: productForm.sku.trim() || null,
    category: productForm.category.trim(),
    description: productForm.description.trim() || null,
    attributes: buildAttributesObject(),
    is_active: productForm.is_active,
  }

  try {
    if (editingProduct.value) {
      const updated = await eventsApi.updateProduct(
        editingProduct.value.exhibitor_id,
        editingProduct.value.id,
        payload,
      )
      products.value = products.value.map((p) => (p.id === updated.id ? updated : p))
      feedbackMessage.value = `Updated product "${updated.name}".`
    } else {
      const created = await eventsApi.createProduct(productForm.exhibitor_id, payload)
      products.value = [created, ...products.value]
      feedbackMessage.value = `Created product "${created.name}" in MongoDB catalog.`
    }
    showProductModal.value = false
  } catch (err) {
    errorMessage.value = extractApiErrorMessage(err, 'Failed to save product.')
  } finally {
    savingProduct.value = false
  }
}

async function handleDeleteProduct(product: Product): Promise<void> {
  errorMessage.value = null
  feedbackMessage.value = null
  try {
    await eventsApi.deleteProduct(product.exhibitor_id, product.id)
    products.value = products.value.filter((p) => p.id !== product.id)
    feedbackMessage.value = `Deleted product "${product.name}".`
  } catch (err) {
    errorMessage.value = extractApiErrorMessage(err, 'Failed to delete product.')
  }
}

onMounted(loadEvents)
watch(selectedEventSlug, loadEventCatalog)
</script>

<template>
  <div class="space-y-6">
    <div class="flex flex-wrap items-end justify-between gap-4">
      <div>
        <h1 class="text-xl font-semibold text-slate-900">Exhibitors & Product Catalog</h1>
        <p class="mt-0.5 text-sm text-slate-500">
          Manage event exhibitors (PostgreSQL) and flexible product catalogs (MongoDB).
        </p>
      </div>

      <div class="flex flex-wrap items-center gap-2">
        <label for="catalog-event-select" class="sr-only">Select event</label>
        <select
          id="catalog-event-select"
          v-model="selectedEventSlug"
          class="rounded-md border border-slate-300 bg-white px-3 py-2 text-sm text-slate-900 focus:border-slate-900 focus:outline-none"
        >
          <option v-if="events.length === 0" value="">No published events</option>
          <option v-for="evt in events" :key="evt.id" :value="evt.slug">
            {{ evt.title }}
          </option>
        </select>

        <button
          v-if="auth.canManageEvents && selectedEvent"
          type="button"
          class="inline-flex items-center gap-1.5 rounded-md border border-slate-200 bg-white px-3 py-2 text-sm font-medium text-slate-800 hover:bg-slate-50"
          @click="openImportModal"
        >
          <Upload class="h-4 w-4" />
          <span>Import CSV</span>
        </button>

        <button
          v-if="auth.canManageEvents && selectedEvent"
          type="button"
          class="inline-flex items-center gap-1.5 rounded-md border border-slate-200 bg-white px-3 py-2 text-sm font-medium text-slate-800 hover:bg-slate-50"
          @click="showExhibitorModal = true"
        >
          <Building2 class="h-4 w-4" />
          <span>Add Exhibitor</span>
        </button>

        <button
          v-if="exhibitors.length > 0"
          type="button"
          class="inline-flex items-center gap-1.5 rounded-md bg-slate-900 px-3.5 py-2 text-sm font-medium text-white hover:bg-slate-800"
          @click="openCreateProductModal"
        >
          <Plus class="h-4 w-4" />
          <span>Add Product</span>
        </button>
      </div>
    </div>

    <div
      v-if="errorMessage"
      role="alert"
      class="rounded-md border border-rose-200 bg-rose-50 px-4 py-2.5 text-sm text-rose-700"
    >
      {{ errorMessage }}
    </div>

    <div
      v-if="feedbackMessage"
      role="status"
      class="rounded-md border border-emerald-200 bg-emerald-50 px-4 py-2.5 text-sm text-emerald-700"
    >
      {{ feedbackMessage }}
    </div>

    <!-- Exhibitors Table -->
    <section class="rounded-lg border border-slate-200 bg-white">
      <div class="border-b border-slate-200 px-4 py-3">
        <h2 class="text-sm font-semibold text-slate-900">
          Exhibitors ({{ exhibitors.length }})
        </h2>
      </div>
      <div tabindex="0" role="region" aria-label="Exhibitors table" class="data-table-wrapper">
        <table class="w-full border-collapse text-left text-sm">
          <thead class="border-b border-slate-200 bg-slate-50 text-xs font-semibold uppercase tracking-wide text-slate-500">
            <tr>
              <th scope="col" class="px-4 py-2.5">Company</th>
              <th scope="col" class="px-4 py-2.5">Booth</th>
              <th scope="col" class="px-4 py-2.5">Pass Quotas</th>
              <th scope="col" class="px-4 py-2.5">Status</th>
              <th scope="col" class="px-4 py-2.5 text-right">Actions</th>
            </tr>
          </thead>
          <tbody class="divide-y divide-slate-100">
            <tr v-if="loading">
              <td colspan="5" class="px-4 py-6 text-center text-slate-400">Loading...</td>
            </tr>
            <tr v-else-if="exhibitors.length === 0">
              <td colspan="5" class="px-4 py-6 text-center text-slate-500">
                No exhibitors registered for this event yet.
              </td>
            </tr>
            <tr v-for="ex in exhibitors" :key="ex.id" class="hover:bg-slate-50">
              <td class="px-4 py-2.5">
                <p class="font-medium text-slate-900">{{ ex.company_name }}</p>
                <p class="font-mono text-[11px] text-slate-400">{{ ex.id }}</p>
              </td>
              <td class="px-4 py-2.5 font-mono text-xs text-slate-700">
                {{ ex.booth_number || '—' }}
              </td>
              <td class="px-4 py-2.5">
                <div class="flex flex-wrap items-center gap-1.5 text-xs">
                  <span class="rounded border border-slate-200 bg-slate-50 px-2 py-0.5 font-medium text-slate-700">
                    {{ ex.staff_count }} / {{ ex.staff_quota }} Staff
                  </span>
                  <span class="rounded border border-indigo-200 bg-indigo-50 px-2 py-0.5 font-medium text-indigo-700">
                    {{ ex.invitee_count }} / {{ ex.invitee_quota }} Invitees
                  </span>
                </div>
              </td>
              <td class="px-4 py-2.5">
                <StatusBadge :status="ex.status" />
              </td>
              <td class="whitespace-nowrap px-4 py-2.5 text-right">
                <button
                  v-if="canManageExhibitorPasses(ex)"
                  type="button"
                  class="inline-flex items-center gap-1.5 rounded-md border border-slate-200 bg-white px-2.5 py-1.5 text-xs font-medium text-slate-800 hover:bg-slate-100"
                  @click="openPassesModal(ex)"
                >
                  <Users class="h-3.5 w-3.5" />
                  <span>Staff & Invitees</span>
                </button>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </section>

    <!-- MongoDB Products Table -->
    <section class="rounded-lg border border-slate-200 bg-white">
      <div class="border-b border-slate-200 px-4 py-3">
        <h2 class="text-sm font-semibold text-slate-900">
          Products Catalog — MongoDB ({{ products.length }})
        </h2>
      </div>
      <div tabindex="0" role="region" aria-label="Products catalog table" class="data-table-wrapper">
        <table class="w-full border-collapse text-left text-sm">
          <thead class="border-b border-slate-200 bg-slate-50 text-xs font-semibold uppercase tracking-wide text-slate-500">
            <tr>
              <th scope="col" class="px-4 py-2.5">Product</th>
              <th scope="col" class="px-4 py-2.5">Category</th>
              <th scope="col" class="px-4 py-2.5">Dynamic Attributes</th>
              <th scope="col" class="px-4 py-2.5 text-right">Actions</th>
            </tr>
          </thead>
          <tbody class="divide-y divide-slate-100">
            <tr v-if="loading">
              <td colspan="4" class="px-4 py-6 text-center text-slate-400">Loading...</td>
            </tr>
            <tr v-else-if="products.length === 0">
              <td colspan="4" class="px-4 py-6 text-center text-slate-500">
                No products added yet. Click "Add Product" to create one with custom attributes.
              </td>
            </tr>
            <tr v-for="product in products" :key="product.id" class="hover:bg-slate-50">
              <td class="px-4 py-3">
                <p class="font-medium text-slate-900">{{ product.name }}</p>
                <p class="text-xs text-slate-500">
                  {{ exhibitorMap.get(product.exhibitor_id)?.company_name || product.exhibitor_id }}
                  <template v-if="product.sku"> · SKU: {{ product.sku }}</template>
                </p>
              </td>
              <td class="whitespace-nowrap px-4 py-3">
                <span class="rounded border border-slate-200 bg-slate-50 px-2 py-0.5 text-xs font-medium capitalize text-slate-700">
                  {{ product.category }}
                </span>
              </td>
              <td class="px-4 py-3">
                <div class="flex flex-wrap gap-1.5">
                  <span
                    v-for="[k, v] in Object.entries(product.attributes)"
                    :key="k"
                    class="rounded bg-slate-100 px-2 py-0.5 text-xs text-slate-700"
                  >
                    <strong class="font-medium">{{ k }}:</strong> {{ formatAttributeValue(v) }}
                  </span>
                  <span v-if="Object.keys(product.attributes).length === 0" class="text-xs text-slate-400">
                    —
                  </span>
                </div>
              </td>
              <td class="whitespace-nowrap px-4 py-3 text-right">
                <div class="inline-flex items-center gap-1">
                  <button
                    type="button"
                    aria-label="Edit product"
                    class="rounded border border-slate-200 bg-white p-1.5 text-slate-600 hover:bg-slate-100 hover:text-slate-900"
                    @click="openEditProductModal(product)"
                  >
                    <Pencil class="h-3.5 w-3.5" />
                  </button>
                  <button
                    type="button"
                    aria-label="Delete product"
                    class="rounded border border-rose-200 bg-white p-1.5 text-rose-600 hover:bg-rose-50"
                    @click="handleDeleteProduct(product)"
                  >
                    <Trash2 class="h-3.5 w-3.5" />
                  </button>
                </div>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </section>

    <!-- Bulk CSV Import Exhibitors Modal -->
    <BaseModal
      :open="showImportModal"
      :title="`Import Exhibitors CSV — ${selectedEvent?.title ?? ''}`"
      max-width-class="max-w-xl"
      @close="showImportModal = false"
    >
      <div class="space-y-4">
        <div class="flex flex-wrap items-center justify-between gap-2 rounded-md border border-slate-200 bg-slate-50 px-3.5 py-2.5 text-xs text-slate-600">
          <div>
            <p class="font-medium text-slate-800">Supported CSV columns (max 500 rows, 2MB)</p>
            <p class="mt-0.5 font-mono text-[11px] text-slate-500">
              company_name*, email*, booth_number, staff_quota, invitee_quota, description
            </p>
          </div>
          <button
            type="button"
            class="inline-flex items-center gap-1.5 rounded border border-slate-300 bg-white px-2.5 py-1.5 text-xs font-medium text-slate-800 hover:bg-slate-100"
            @click="downloadSampleCsv"
          >
            <Download class="h-3.5 w-3.5" />
            <span>Download Sample CSV</span>
          </button>
        </div>

        <div
          v-if="importError"
          role="alert"
          class="rounded-md border border-rose-200 bg-rose-50 px-3 py-2 text-xs text-rose-700"
        >
          {{ importError }}
        </div>

        <form class="space-y-3" @submit.prevent="handleImportCsv">
          <div>
            <label for="exhibitor-csv-file" class="block text-sm font-medium text-slate-700">
              CSV File
            </label>
            <input
              id="exhibitor-csv-file"
              ref="importFileInputRef"
              type="file"
              accept=".csv,text/csv"
              required
              :disabled="importingCsv"
              class="mt-1 block w-full rounded-md border border-slate-300 bg-white px-3 py-2 text-sm text-slate-700 file:mr-3 file:rounded file:border-0 file:bg-slate-900 file:px-3 file:py-1 file:text-xs file:font-medium file:text-white hover:file:bg-slate-800"
              @change="handleCsvFileChange"
            />
            <p class="mt-1 text-xs text-slate-500">
              New exhibitor accounts are provisioned automatically and emailed onboarding credentials.
            </p>
          </div>

          <div class="flex justify-end gap-2">
            <button
              type="button"
              class="rounded-md border border-slate-200 px-3.5 py-2 text-sm font-medium text-slate-700 hover:bg-slate-50"
              @click="showImportModal = false"
            >
              Close
            </button>
            <button
              type="submit"
              :disabled="importingCsv || !importFile"
              class="inline-flex items-center gap-1.5 rounded-md bg-slate-900 px-4 py-2 text-sm font-medium text-white hover:bg-slate-800 disabled:cursor-not-allowed disabled:opacity-50"
            >
              <Upload class="h-4 w-4" />
              <span>{{ importingCsv ? 'Importing...' : 'Upload & Import' }}</span>
            </button>
          </div>
        </form>

        <!-- Structured Import Result Summary -->
        <div v-if="importResult" class="space-y-3 border-t border-slate-200 pt-4">
          <div class="grid grid-cols-3 gap-2.5 text-center">
            <div class="rounded-md border border-emerald-200 bg-emerald-50 p-2.5">
              <p class="text-lg font-semibold text-emerald-800">{{ importResult.created }}</p>
              <p class="text-xs font-medium text-emerald-700">Created</p>
            </div>
            <div class="rounded-md border border-amber-200 bg-amber-50 p-2.5">
              <p class="text-lg font-semibold text-amber-800">{{ importResult.skipped }}</p>
              <p class="text-xs font-medium text-amber-700">Skipped</p>
            </div>
            <div class="rounded-md border border-rose-200 bg-rose-50 p-2.5">
              <p class="text-lg font-semibold text-rose-800">{{ importResult.failed }}</p>
              <p class="text-xs font-medium text-rose-700">Failed</p>
            </div>
          </div>

          <div v-if="importResult.errors.length > 0" class="overflow-x-auto rounded-md border border-rose-200">
            <table class="w-full border-collapse text-left text-xs">
              <thead class="bg-rose-50 font-semibold uppercase tracking-wide text-rose-700">
                <tr>
                  <th scope="col" class="px-3 py-2">Row #</th>
                  <th scope="col" class="px-3 py-2">Email</th>
                  <th scope="col" class="px-3 py-2">Reason</th>
                </tr>
              </thead>
              <tbody class="divide-y divide-rose-100 bg-white">
                <tr v-for="errRow in importResult.errors" :key="`${errRow.row}-${errRow.email}`">
                  <td class="whitespace-nowrap px-3 py-2 font-mono text-slate-700">{{ errRow.row }}</td>
                  <td class="px-3 py-2 font-mono text-slate-700">{{ errRow.email || '—' }}</td>
                  <td class="px-3 py-2 text-rose-700">{{ errRow.reason }}</td>
                </tr>
              </tbody>
            </table>
          </div>
        </div>
      </div>
    </BaseModal>

    <!-- Add Exhibitor Modal -->
    <BaseModal
      :open="showExhibitorModal"
      :title="`Add Exhibitor — ${selectedEvent?.title ?? ''}`"
      @close="showExhibitorModal = false"
    >
      <form class="space-y-4" @submit.prevent="handleCreateExhibitor">
        <div>
          <label for="ex-company" class="block text-sm font-medium text-slate-700">Company name</label>
          <input
            id="ex-company"
            v-model="exhibitorForm.company_name"
            type="text"
            required
            class="mt-1 block w-full rounded-md border border-slate-300 px-3 py-2 text-sm focus:border-slate-900 focus:outline-none"
          />
        </div>

        <div class="grid gap-3 sm:grid-cols-2">
          <div>
            <label for="ex-booth" class="block text-sm font-medium text-slate-700">Booth number</label>
            <input
              id="ex-booth"
              v-model="exhibitorForm.booth_number"
              type="text"
              placeholder="A14"
              class="mt-1 block w-full rounded-md border border-slate-300 px-3 py-2 text-sm focus:border-slate-900 focus:outline-none"
            />
          </div>
          <div>
            <label for="ex-status" class="block text-sm font-medium text-slate-700">Status</label>
            <select
              id="ex-status"
              v-model="exhibitorForm.status"
              class="mt-1 block w-full rounded-md border border-slate-300 bg-white px-3 py-2 text-sm focus:border-slate-900 focus:outline-none"
            >
              <option value="approved">Approved</option>
              <option value="pending">Pending</option>
            </select>
          </div>
        </div>

        <div class="grid gap-3 sm:grid-cols-2">
          <div>
            <label for="ex-staff-quota" class="block text-sm font-medium text-slate-700">
              Staff pass quota
            </label>
            <input
              id="ex-staff-quota"
              v-model.number="exhibitorForm.staff_quota"
              type="number"
              min="0"
              max="10000"
              required
              class="mt-1 block w-full rounded-md border border-slate-300 px-3 py-2 text-sm focus:border-slate-900 focus:outline-none"
            />
          </div>
          <div>
            <label for="ex-invitee-quota" class="block text-sm font-medium text-slate-700">
              Guest invitee quota
            </label>
            <input
              id="ex-invitee-quota"
              v-model.number="exhibitorForm.invitee_quota"
              type="number"
              min="0"
              max="10000"
              required
              class="mt-1 block w-full rounded-md border border-slate-300 px-3 py-2 text-sm focus:border-slate-900 focus:outline-none"
            />
          </div>
        </div>

        <div>
          <label for="ex-website" class="block text-sm font-medium text-slate-700">Website (optional)</label>
          <input
            id="ex-website"
            v-model="exhibitorForm.website"
            type="url"
            placeholder="https://example.com"
            class="mt-1 block w-full rounded-md border border-slate-300 px-3 py-2 text-sm focus:border-slate-900 focus:outline-none"
          />
        </div>

        <div>
          <label for="ex-owner" class="block text-sm font-medium text-slate-700">
            Owner User UUID (optional)
          </label>
          <input
            id="ex-owner"
            v-model="exhibitorForm.owner_user_id"
            type="text"
            class="mt-1 block w-full rounded-md border border-slate-300 px-3 py-2 font-mono text-xs focus:border-slate-900 focus:outline-none"
          />
        </div>

        <div>
          <label for="ex-desc" class="block text-sm font-medium text-slate-700">Description</label>
          <textarea
            id="ex-desc"
            v-model="exhibitorForm.description"
            rows="2"
            class="mt-1 block w-full rounded-md border border-slate-300 px-3 py-2 text-sm focus:border-slate-900 focus:outline-none"
          />
        </div>

        <div class="flex justify-end gap-2 pt-2">
          <button
            type="button"
            class="rounded-md border border-slate-200 px-3.5 py-2 text-sm font-medium text-slate-700 hover:bg-slate-50"
            @click="showExhibitorModal = false"
          >
            Cancel
          </button>
          <button
            type="submit"
            :disabled="savingExhibitor"
            class="rounded-md bg-slate-900 px-4 py-2 text-sm font-medium text-white hover:bg-slate-800 disabled:opacity-60"
          >
            {{ savingExhibitor ? 'Adding...' : 'Add Exhibitor' }}
          </button>
        </div>
      </form>
    </BaseModal>

    <!-- Create / Edit MongoDB Product Modal -->
    <BaseModal
      :open="showProductModal"
      :title="editingProduct ? 'Edit Product' : 'Add Product to MongoDB Catalog'"
      max-width-class="max-w-xl"
      @close="showProductModal = false"
    >
      <form class="space-y-4" @submit.prevent="handleSaveProduct">
        <div v-if="!editingProduct">
          <label for="prod-exhibitor" class="block text-sm font-medium text-slate-700">Exhibitor</label>
          <select
            id="prod-exhibitor"
            v-model="productForm.exhibitor_id"
            required
            class="mt-1 block w-full rounded-md border border-slate-300 bg-white px-3 py-2 text-sm focus:border-slate-900 focus:outline-none"
          >
            <option v-for="ex in exhibitors" :key="ex.id" :value="ex.id">
              {{ ex.company_name }}{{ ex.booth_number ? ` (Booth ${ex.booth_number})` : '' }}
            </option>
          </select>
        </div>

        <div class="grid gap-3 sm:grid-cols-2">
          <div>
            <label for="prod-name" class="block text-sm font-medium text-slate-700">Product name</label>
            <input
              id="prod-name"
              v-model="productForm.name"
              type="text"
              required
              class="mt-1 block w-full rounded-md border border-slate-300 px-3 py-2 text-sm focus:border-slate-900 focus:outline-none"
            />
          </div>
          <div>
            <label for="prod-category" class="block text-sm font-medium text-slate-700">Category</label>
            <input
              id="prod-category"
              v-model="productForm.category"
              type="text"
              required
              placeholder="electronics, textile, food..."
              class="mt-1 block w-full rounded-md border border-slate-300 px-3 py-2 text-sm focus:border-slate-900 focus:outline-none"
            />
          </div>
        </div>

        <div class="grid gap-3 sm:grid-cols-2">
          <div>
            <label for="prod-sku" class="block text-sm font-medium text-slate-700">SKU (optional)</label>
            <input
              id="prod-sku"
              v-model="productForm.sku"
              type="text"
              class="mt-1 block w-full rounded-md border border-slate-300 px-3 py-2 font-mono text-xs focus:border-slate-900 focus:outline-none"
            />
          </div>
          <div class="flex items-end pb-2">
            <label class="inline-flex items-center gap-2 text-sm text-slate-700">
              <input v-model="productForm.is_active" type="checkbox" class="rounded border-slate-300" />
              <span>Active in catalog</span>
            </label>
          </div>
        </div>

        <div>
          <label for="prod-desc" class="block text-sm font-medium text-slate-700">Description</label>
          <textarea
            id="prod-desc"
            v-model="productForm.description"
            rows="2"
            class="mt-1 block w-full rounded-md border border-slate-300 px-3 py-2 text-sm focus:border-slate-900 focus:outline-none"
          />
        </div>

        <!-- Dynamic Key-Value Attributes Builder -->
        <div class="rounded-md border border-slate-200 bg-slate-50 p-3">
          <div class="flex items-center justify-between">
            <div>
              <p class="text-xs font-semibold uppercase tracking-wide text-slate-700">
                Flexible Attributes (MongoDB)
              </p>
              <p class="text-[11px] text-slate-500">
                Add industry-specific specs (e.g. voltage = 24V, sizes = ["S","M","L"]).
              </p>
            </div>
            <button
              type="button"
              class="inline-flex items-center gap-1 rounded border border-slate-300 bg-white px-2.5 py-1 text-xs font-medium text-slate-800 hover:bg-slate-100"
              @click="addAttributeRow()"
            >
              <Plus class="h-3 w-3" />
              <span>Add Row</span>
            </button>
          </div>

          <div class="mt-3 space-y-2">
            <div v-for="row in attributeRows" :key="row.id" class="flex items-center gap-2">
              <input
                v-model="row.key"
                type="text"
                placeholder="Attribute key (e.g. voltage)"
                aria-label="Attribute key"
                class="w-2/5 rounded border border-slate-300 bg-white px-2.5 py-1.5 text-xs focus:border-slate-900 focus:outline-none"
              />
              <input
                v-model="row.value"
                type="text"
                placeholder='Value (e.g. 24V or ["S","M"])'
                aria-label="Attribute value"
                class="flex-1 rounded border border-slate-300 bg-white px-2.5 py-1.5 text-xs focus:border-slate-900 focus:outline-none"
              />
              <button
                type="button"
                aria-label="Remove attribute row"
                class="rounded p-1.5 text-slate-400 hover:bg-slate-200 hover:text-rose-600"
                @click="removeAttributeRow(row.id)"
              >
                <Trash2 class="h-3.5 w-3.5" />
              </button>
            </div>
          </div>
        </div>

        <div class="flex justify-end gap-2 pt-2">
          <button
            type="button"
            class="rounded-md border border-slate-200 px-3.5 py-2 text-sm font-medium text-slate-700 hover:bg-slate-50"
            @click="showProductModal = false"
          >
            Cancel
          </button>
          <button
            type="submit"
            :disabled="savingProduct"
            class="rounded-md bg-slate-900 px-4 py-2 text-sm font-medium text-white hover:bg-slate-800 disabled:opacity-60"
          >
            {{ savingProduct ? 'Saving...' : editingProduct ? 'Update Product' : 'Create Product' }}
          </button>
        </div>
      </form>
    </BaseModal>

    <!-- Exhibitor Staff & Invitees Modal -->
    <BaseModal
      :open="showPassesModal"
      :title="`Staff & Invitees — ${activeExhibitor?.company_name ?? ''}`"
      max-width-class="max-w-2xl"
      @close="showPassesModal = false"
    >
      <div v-if="activeExhibitor" class="space-y-4">
        <!-- Live usage counters -->
        <div class="flex flex-wrap items-center justify-between gap-3 rounded-md border border-slate-200 bg-slate-50 px-3.5 py-2.5">
          <div class="flex flex-wrap items-center gap-2 text-xs font-medium">
            <span class="rounded border border-slate-300 bg-white px-2.5 py-1 text-slate-800">
              {{ activeExhibitor.staff_count }} / {{ activeExhibitor.staff_quota }} Staff
            </span>
            <span class="rounded border border-indigo-200 bg-indigo-50 px-2.5 py-1 text-indigo-800">
              {{ activeExhibitor.invitee_count }} / {{ activeExhibitor.invitee_quota }} Invitees
            </span>
          </div>

          <!-- Organizer / Super Admin Quota Editor -->
          <form
            v-if="auth.canManageEvents"
            class="flex flex-wrap items-center gap-2 text-xs"
            @submit.prevent="handleSaveQuotas"
          >
            <label class="flex items-center gap-1 text-slate-600">
              <span>Staff:</span>
              <input
                v-model.number="quotaForm.staff_quota"
                type="number"
                min="0"
                max="10000"
                aria-label="Edit staff quota"
                class="w-16 rounded border border-slate-300 bg-white px-2 py-1 text-xs text-slate-900 focus:border-slate-900 focus:outline-none"
              />
            </label>
            <label class="flex items-center gap-1 text-slate-600">
              <span>Invitees:</span>
              <input
                v-model.number="quotaForm.invitee_quota"
                type="number"
                min="0"
                max="10000"
                aria-label="Edit invitee quota"
                class="w-16 rounded border border-slate-300 bg-white px-2 py-1 text-xs text-slate-900 focus:border-slate-900 focus:outline-none"
              />
            </label>
            <button
              type="submit"
              :disabled="savingQuotas"
              class="rounded bg-slate-900 px-2.5 py-1 text-xs font-medium text-white hover:bg-slate-800 disabled:opacity-50"
            >
              {{ savingQuotas ? 'Saving...' : 'Update Quotas' }}
            </button>
          </form>
        </div>

        <div
          v-if="passesError"
          role="alert"
          class="rounded-md border border-rose-200 bg-rose-50 px-3 py-2 text-xs text-rose-700"
        >
          {{ passesError }}
        </div>

        <div
          v-if="passesNotice"
          role="status"
          class="rounded-md border border-emerald-200 bg-emerald-50 px-3 py-2 text-xs text-emerald-700"
        >
          {{ passesNotice }}
        </div>

        <!-- Tabs -->
        <div class="flex gap-2 border-b border-slate-200">
          <button
            type="button"
            :class="[
              'border-b-2 px-3 py-2 text-sm font-medium',
              passesTab === 'staff'
                ? 'border-slate-900 text-slate-900'
                : 'border-transparent text-slate-500 hover:text-slate-800',
            ]"
            @click="passesTab = 'staff'"
          >
            Staff ({{ activeExhibitor.staff_count }} / {{ activeExhibitor.staff_quota }})
          </button>
          <button
            type="button"
            :class="[
              'border-b-2 px-3 py-2 text-sm font-medium',
              passesTab === 'invitees'
                ? 'border-slate-900 text-slate-900'
                : 'border-transparent text-slate-500 hover:text-slate-800',
            ]"
            @click="passesTab = 'invitees'"
          >
            Guest Invitees ({{ activeExhibitor.invitee_count }} / {{ activeExhibitor.invitee_quota }})
          </button>
        </div>

        <!-- Staff Tab -->
        <div v-if="passesTab === 'staff'" class="space-y-4">
          <p class="flex items-center gap-1.5 text-xs text-slate-500">
            <Mail class="h-3.5 w-3.5 text-slate-400" />
            <span>Exhibitor staff QR pass will be emailed automatically.</span>
          </p>

          <form
            class="space-y-3 rounded-md border border-slate-200 bg-slate-50 p-3.5"
            @submit.prevent="handleAddStaff"
          >
            <div v-if="staffQuotaReached" class="text-xs font-medium text-amber-800">
              Staff quota reached ({{ activeExhibitor.staff_count }} / {{ activeExhibitor.staff_quota }}).
            </div>

            <div class="grid gap-3 sm:grid-cols-3">
              <div>
                <label for="staff-name" class="block text-xs font-medium text-slate-700">Name *</label>
                <input
                  id="staff-name"
                  v-model="staffForm.name"
                  type="text"
                  required
                  :disabled="staffQuotaReached || addingStaff"
                  placeholder="Full name"
                  class="mt-1 block w-full rounded-md border border-slate-300 bg-white px-2.5 py-1.5 text-sm focus:border-slate-900 focus:outline-none disabled:bg-slate-100"
                />
              </div>
              <div>
                <label for="staff-email" class="block text-xs font-medium text-slate-700">Email *</label>
                <input
                  id="staff-email"
                  v-model="staffForm.email"
                  type="email"
                  required
                  :disabled="staffQuotaReached || addingStaff"
                  placeholder="staff@company.com"
                  class="mt-1 block w-full rounded-md border border-slate-300 bg-white px-2.5 py-1.5 text-sm focus:border-slate-900 focus:outline-none disabled:bg-slate-100"
                />
              </div>
              <div>
                <label for="staff-title" class="block text-xs font-medium text-slate-700">Title (optional)</label>
                <input
                  id="staff-title"
                  v-model="staffForm.title"
                  type="text"
                  :disabled="staffQuotaReached || addingStaff"
                  placeholder="Booth Lead"
                  class="mt-1 block w-full rounded-md border border-slate-300 bg-white px-2.5 py-1.5 text-sm focus:border-slate-900 focus:outline-none disabled:bg-slate-100"
                />
              </div>
            </div>

            <div class="flex justify-end">
              <button
                type="submit"
                :disabled="staffQuotaReached || addingStaff"
                class="rounded-md bg-slate-900 px-3.5 py-1.5 text-xs font-medium text-white hover:bg-slate-800 disabled:cursor-not-allowed disabled:bg-slate-300 disabled:text-slate-600"
              >
                {{ addingStaff ? 'Issuing Pass...' : 'Add Staff & Email Pass' }}
              </button>
            </div>
          </form>

          <div v-if="loadingPasses" class="py-4 text-center text-xs text-slate-400">
            Loading staff list...
          </div>
          <div v-else-if="staffList.length === 0" class="py-4 text-center text-xs text-slate-500">
            No exhibitor staff added yet.
          </div>
          <ul v-else class="divide-y divide-slate-100 rounded-md border border-slate-200">
            <li
              v-for="member in staffList"
              :key="member.id"
              class="flex items-center justify-between px-3.5 py-2.5 text-sm"
            >
              <div>
                <p class="font-medium text-slate-900">{{ member.name }}</p>
                <p class="text-xs text-slate-500">
                  {{ member.email }}
                  <template v-if="member.title"> · {{ member.title }}</template>
                </p>
              </div>
              <span class="rounded bg-slate-900 px-2 py-0.5 text-[11px] font-semibold uppercase text-white">
                Exhibitor
              </span>
            </li>
          </ul>
        </div>

        <!-- Invitees Tab -->
        <div v-else class="space-y-4">
          <p class="flex items-center gap-1.5 text-xs text-slate-500">
            <Mail class="h-3.5 w-3.5 text-slate-400" />
            <span>Official QR invitation will be emailed automatically.</span>
          </p>

          <form
            class="space-y-3 rounded-md border border-slate-200 bg-slate-50 p-3.5"
            @submit.prevent="handleAddInvitee"
          >
            <div v-if="inviteeQuotaReached" class="text-xs font-medium text-amber-800">
              Invitee quota reached ({{ activeExhibitor.invitee_count }} / {{ activeExhibitor.invitee_quota }}).
            </div>

            <div class="grid gap-3 sm:grid-cols-2">
              <div>
                <label for="inv-name" class="block text-xs font-medium text-slate-700">Guest Name *</label>
                <input
                  id="inv-name"
                  v-model="inviteeForm.name"
                  type="text"
                  required
                  :disabled="inviteeQuotaReached || addingInvitee"
                  placeholder="Full name"
                  class="mt-1 block w-full rounded-md border border-slate-300 bg-white px-2.5 py-1.5 text-sm focus:border-slate-900 focus:outline-none disabled:bg-slate-100"
                />
              </div>
              <div>
                <label for="inv-email" class="block text-xs font-medium text-slate-700">Guest Email *</label>
                <input
                  id="inv-email"
                  v-model="inviteeForm.email"
                  type="email"
                  required
                  :disabled="inviteeQuotaReached || addingInvitee"
                  placeholder="guest@partner.com"
                  class="mt-1 block w-full rounded-md border border-slate-300 bg-white px-2.5 py-1.5 text-sm focus:border-slate-900 focus:outline-none disabled:bg-slate-100"
                />
              </div>
              <div>
                <label for="inv-company" class="block text-xs font-medium text-slate-700">Company (optional)</label>
                <input
                  id="inv-company"
                  v-model="inviteeForm.company"
                  type="text"
                  :disabled="inviteeQuotaReached || addingInvitee"
                  placeholder="Partner Organization"
                  class="mt-1 block w-full rounded-md border border-slate-300 bg-white px-2.5 py-1.5 text-sm focus:border-slate-900 focus:outline-none disabled:bg-slate-100"
                />
              </div>
              <div>
                <label for="inv-title" class="block text-xs font-medium text-slate-700">Title (optional)</label>
                <input
                  id="inv-title"
                  v-model="inviteeForm.title"
                  type="text"
                  :disabled="inviteeQuotaReached || addingInvitee"
                  placeholder="Director"
                  class="mt-1 block w-full rounded-md border border-slate-300 bg-white px-2.5 py-1.5 text-sm focus:border-slate-900 focus:outline-none disabled:bg-slate-100"
                />
              </div>
            </div>

            <div class="flex justify-end">
              <button
                type="submit"
                :disabled="inviteeQuotaReached || addingInvitee"
                class="rounded-md bg-slate-900 px-3.5 py-1.5 text-xs font-medium text-white hover:bg-slate-800 disabled:cursor-not-allowed disabled:bg-slate-300 disabled:text-slate-600"
              >
                {{ addingInvitee ? 'Sending Invitation...' : 'Send Official Invitation' }}
              </button>
            </div>
          </form>

          <div v-if="loadingPasses" class="py-4 text-center text-xs text-slate-400">
            Loading invitees...
          </div>
          <div v-else-if="inviteeList.length === 0" class="py-4 text-center text-xs text-slate-500">
            No guests invited yet.
          </div>
          <ul v-else class="divide-y divide-slate-100 rounded-md border border-slate-200">
            <li
              v-for="guest in inviteeList"
              :key="guest.id"
              class="flex items-center justify-between px-3.5 py-2.5 text-sm"
            >
              <div>
                <p class="font-medium text-slate-900">{{ guest.name }}</p>
                <p class="text-xs text-slate-500">
                  {{ guest.email }}
                  <template v-if="guest.company"> · {{ guest.company }}</template>
                  <template v-if="guest.title"> ({{ guest.title }})</template>
                </p>
              </div>
              <span class="rounded border border-indigo-200 bg-indigo-50 px-2 py-0.5 text-[11px] font-semibold uppercase text-indigo-700">
                Guest
              </span>
            </li>
          </ul>
        </div>
      </div>
    </BaseModal>
  </div>
</template>
