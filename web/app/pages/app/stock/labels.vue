<script setup lang="ts">
import QRCode from 'qrcode'
import type { LotDetail } from '~/types'

// Etiquetas dos lotes, para a impressora de etiquetas (ou qualquer
// impressora): /app/stock/labels?lots=12,13&copies=2
// Uma etiqueta por pilha ou pallet: o dia da entrada em letra grande (a cor
// vem do rolo colorido do dia), o produto, o fornecedor e o QR Code do lote.
// Lote Faisão Select: faixa "FAISÃO SELECT" e o lote de origem (uma etiqueta
// por caixa classificada: copies = quantidade).
definePageMeta({ layout: false, permission: 'stock.view' })
useHead({ title: 'Etiquetas · CEASA Fruit' })

const route = useRoute()
const api = useApi()
const ids = String(route.query.lots ?? '').split(',').map(Number).filter(Boolean)
const copies = ref(Math.max(1, Math.min(200, Number(route.query.copies) || 1)))

const { data: lots } = await useAsyncData(`labels-${ids.join('-')}`, async () => {
  const all = await Promise.all(ids.map(id => api.GET('/stock/lots/{id}', { params: { path: { id } } })))
  return all.map(r => r.data).filter(Boolean) as LotDetail[]
})

// QR Code com o código do lote (L123): é o que o leitor ou a câmera lê na separação.
const qr = ref<Record<number, string>>({})
onMounted(async () => {
  for (const l of lots.value ?? []) qr.value[l.id] = await QRCode.toDataURL(l.code, { margin: 0, width: 300, errorCorrectionLevel: 'M' })
})

const labels = computed(() => (lots.value ?? []).flatMap(l => Array.from({ length: copies.value }, (_, i) => ({ lot: l, key: `${l.id}-${i}` }))))
const date = (s: string) => new Date(`${s}T12:00:00`).toLocaleDateString('pt-BR', { day: '2-digit', month: '2-digit' })
const { get: dayColor } = useDayColors()
const printNow = () => window.print()
const qty = (l: LotDetail) => `${Number(l.quantity).toLocaleString('pt-BR', { maximumFractionDigits: 3 })} ${stockUnitShort[l.stockUnit as keyof typeof stockUnitShort] ?? ''}`
</script>

<template>
  <div class="labels-page">
    <div class="no-print toolbar">
      <span>{{ labels.length }} {{ labels.length === 1 ? 'etiqueta' : 'etiquetas' }} · 100 × 60 mm</span>
      <label>Cópias de cada <input v-model.number="copies" type="number" min="1" max="200"></label>
      <button type="button" data-testid="print-labels" @click="printNow">
        Imprimir
      </button>
    </div>
    <div v-for="l in labels" :key="l.key" class="label" :class="{ select: l.lot.line === 'select' }" data-testid="lot-label">
      <div class="day" :style="{ background: dayColor(l.lot.weekday).bg, color: dayColor(l.lot.weekday).text }">
        {{ weekdayLabels[l.lot.weekday as keyof typeof weekdayLabels].toUpperCase() }} · {{ date(l.lot.receivedOn) }}
      </div>
      <div v-if="l.lot.line === 'select'" class="select-band" data-testid="label-select">
        FAISÃO SELECT
      </div>
      <div class="body">
        <div class="info">
          <p class="product">
            {{ l.lot.product.name }}
          </p>
          <p>{{ l.lot.supplier.name }}</p>
          <p>{{ qty(l.lot) }}<template v-if="l.lot.expiresOn">
            · vence {{ date(l.lot.expiresOn) }}
          </template></p>
          <p class="code">
            {{ l.lot.code }}<span v-if="l.lot.parentCode" class="from"> · de {{ l.lot.parentCode }}</span>
          </p>
        </div>
        <img v-if="qr[l.lot.id]" :src="qr[l.lot.id]" :alt="`QR Code do lote ${l.lot.code}`" class="qr">
      </div>
    </div>
  </div>
</template>

<style scoped>
.labels-page { font-family: "Plus Jakarta Sans Variable", system-ui, sans-serif; color: #000; background: #e5e7eb; min-height: 100vh; padding: 16px; }
.toolbar { display: flex; flex-wrap: wrap; gap: 12px; align-items: center; margin-bottom: 16px; font-size: 14px; }
.toolbar input { width: 56px; margin-left: 4px; padding: 2px 4px; border: 1px solid #9ca3af; border-radius: 4px; background: #fff; }
.toolbar button { padding: 6px 14px; border-radius: 6px; background: #111827; color: #fff; font-weight: 600; }
.label { width: 100mm; height: 60mm; background: #fff; margin-bottom: 8px; display: flex; flex-direction: column; overflow: hidden; box-sizing: border-box; border: 1px solid #d1d5db; }
.day { font-size: 22px; font-weight: 800; letter-spacing: 1px; padding: 2mm 3mm; text-align: center; }
.body { flex: 1; display: flex; gap: 3mm; padding: 2mm 3mm; align-items: center; }
.info { flex: 1; min-width: 0; font-size: 12px; line-height: 1.3; }
.info p { margin: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.product { font-size: 17px; font-weight: 800; white-space: normal !important; }
.code { font-size: 20px; font-weight: 800; margin-top: 1mm !important; }
.qr { width: 30mm; height: 30mm; }
.select-band { background: #0b4a36; color: #fff; font-size: 13px; font-weight: 800; letter-spacing: 3px; text-align: center; padding: 0.8mm 0; }
.select .qr { width: 27mm; height: 27mm; }
.from { font-size: 12px; font-weight: 600; }
@media print {
  @page { size: 100mm 60mm; margin: 0; }
  .labels-page { background: none; padding: 0; }
  .no-print { display: none; }
  .label { border: none; margin: 0; page-break-after: always; }
  /* A cor de fundo do dia não sai na térmica (o rolo já é colorido): fica o nome do dia em destaque. */
  .day, .select-band { -webkit-print-color-adjust: exact; print-color-adjust: exact; }
}
</style>
