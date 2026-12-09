<script setup lang="ts">
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { Building2, Pencil, Plus, Trash2 } from 'lucide-vue-next'
import { extractApiErrorMessage } from '@/api/client'
import { eventsApi } from '@/api/services'
import BaseModal from '@/components/BaseModal.vue'
import StatusBadge from '@/components/StatusBadge.vue'
import { useAuthStore } from '@/stores/auth'
import type {
  EventItem,
  Exhibitor,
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
})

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
    })
    exhibitors.value = [created, ...exhibitors.value]
    showExhibitorModal.value = false
    exhibitorForm.company_name = ''
    exhibitorForm.booth_number = ''
    exhibitorForm.website = ''
    exhibitorForm.description = ''
    exhibitorForm.owner_user_id = ''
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
              <th scope="col" class="px-4 py-2.5">Status</th>
            </tr>
          </thead>
          <tbody class="divide-y divide-slate-100">
            <tr v-if="loading">
              <td colspan="3" class="px-4 py-6 text-center text-slate-400">Loading...</td>
            </tr>
            <tr v-else-if="exhibitors.length === 0">
              <td colspan="3" class="px-4 py-6 text-center text-slate-500">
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
                <StatusBadge :status="ex.status" />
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
  </div>
</template>
