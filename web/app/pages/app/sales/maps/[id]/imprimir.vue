<script setup lang="ts">
import type { StoreOrder } from '~/types'

// Impressão do mapa (A4):
//   ?tipo=separacao  separação geral: o total de cada produto, para tirar da
//                    câmara de uma vez (e a quebra por loja)
//   ?tipo=romaneio   romaneio por loja: uma página por loja, para conferir a
//                    carga e colher a assinatura de quem recebeu
definePageMeta({ layout: false, permission: 'sales.view' })

const route = useRoute()
const api = useApi()
const id = Number(route.params.id)
const kind = computed(() => (route.query.tipo === 'romaneio' ? 'romaneio' : 'separacao'))
useHead({ title: `${kind.value === 'romaneio' ? 'Romaneio' : 'Separação'} · Mapa ${id}` })

const { data: o } = await useAsyncData(`store-order-print-${id}`, async () => {
  const { data } = await api.GET('/store-orders/{id}', { params: { path: { id } } })
  return (data ?? null) as StoreOrder | null
})
const company = computed(() => useAuthStore().company?.name ?? '')
const num = (s: string | number, max = 3) => Number(s).toLocaleString('pt-BR', { maximumFractionDigits: max })
const money = (s: string | number) => Number(s).toLocaleString('pt-BR', { style: 'currency', currency: 'BRL' })
const unit = (u: string) => (stockUnitShort as Record<string, string>)[u] ?? u
const day = (s: string) => formatDate(`${s}T12:00:00`)
// Uma loja: as linhas com quantidade nela.
const storeLines = (i: number) => (o.value?.lines ?? []).filter(l => Number(l.quantities[i]) > 0)
const stockOf = (q: string, factor: string) => Number(q) / Number(factor)
const printNow = () => window.print()
onMounted(() => { if (route.query.print) setTimeout(printNow, 300) })
</script>

<template>
  <div v-if="o" class="print-page">
    <div class="no-print toolbar">
      <button type="button" @click="printNow">
        Imprimir
      </button>
    </div>

    <!-- Separação geral -->
    <section v-if="kind === 'separacao'">
      <header>
        <h1>Separação geral · Mapa {{ o.id }}</h1>
        <p>{{ company }} · {{ o.customerName }} · entrega {{ day(o.deliveryDate) }} · {{ o.unitName }} · {{ o.stores.length }} lojas</p>
      </header>
      <table data-testid="print-picking">
        <thead>
          <tr>
            <th class="left">
              Produto
            </th>
            <th>Separar</th>
            <th>Pedido</th>
            <th class="left">
              Por loja
            </th>
            <th>✓</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="l in o.lines" :key="l.id">
            <td class="left">
              <strong>{{ l.productName }}</strong>
              <small v-if="l.customerDescription"><br>{{ l.customerDescription }}</small>
            </td>
            <td class="big">
              {{ num(l.stockQuantity) }} {{ unit(l.stockUnit) }}
            </td>
            <td>{{ num(l.totalQuantity) }}<small v-if="Number(l.factor) !== 1"> ({{ num(l.factor) }}/{{ unit(l.stockUnit) }})</small></td>
            <td class="left small">
              <template v-for="(s, i) in o.stores" :key="s.id">
                <span v-if="Number(l.quantities[i]) > 0" class="chip">{{ s.code }}: {{ num(stockOf(l.quantities[i]!, l.factor), 2) }}</span>
              </template>
            </td>
            <td class="check" />
          </tr>
        </tbody>
      </table>
    </section>

    <!-- Romaneio por loja -->
    <template v-else>
      <section v-for="(s, i) in o.stores" :key="s.id" class="store">
        <header>
          <h1>Romaneio · Loja {{ s.code }} {{ s.name }}</h1>
          <p>
            {{ company }} · {{ s.billingName ?? o.customerName }} · entrega {{ day(o.deliveryDate) }} · Mapa {{ o.id }}<template v-if="s.saleNumber">
              · Venda nº {{ s.saleNumber }}
            </template>
          </p>
          <p v-if="s.address">
            {{ s.address }}
          </p>
        </header>
        <table>
          <thead>
            <tr>
              <th class="left">
                Produto
              </th>
              <th>Qtd.</th>
              <th>Pedido</th>
              <th>Preço</th>
              <th>Total</th>
              <th>Conferido</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="l in storeLines(i)" :key="l.id">
              <td class="left">
                {{ l.productName }}<small v-if="l.customerCode"> · {{ l.customerCode }}</small>
              </td>
              <td>{{ num(stockOf(l.quantities[i]!, l.factor), 2) }} {{ unit(l.stockUnit) }}</td>
              <td>{{ num(l.quantities[i]!) }}</td>
              <td>{{ money(l.unitPrice) }}</td>
              <td>{{ money(Number(l.quantities[i]) * Number(l.unitPrice)) }}</td>
              <td class="check" />
            </tr>
          </tbody>
          <tfoot>
            <tr>
              <td class="left" colspan="4">
                Total da loja
              </td>
              <td>{{ money(s.total) }}</td>
              <td />
            </tr>
          </tfoot>
        </table>
        <div class="sign">
          <span>Recebido por: ______________________________</span>
          <span>Data/hora: ____/____ ____:____</span>
        </div>
      </section>
    </template>
  </div>
</template>

<style scoped>
.print-page { font-family: system-ui, sans-serif; color: #111; background: #fff; padding: 16px; font-size: 12px; }
.toolbar { margin-bottom: 12px; }
.toolbar button { padding: 6px 14px; border: 1px solid #333; border-radius: 6px; background: #fff; cursor: pointer; }
header h1 { font-size: 18px; margin: 0 0 2px; }
header p { margin: 0 0 2px; color: #333; }
table { width: 100%; border-collapse: collapse; margin-top: 10px; }
th, td { border: 1px solid #999; padding: 4px 6px; text-align: right; vertical-align: top; }
th { background: #eee; }
.left { text-align: left; }
.big { font-size: 14px; font-weight: 700; white-space: nowrap; }
.small { font-size: 11px; }
.chip { display: inline-block; margin: 0 6px 2px 0; white-space: nowrap; }
.check { width: 48px; }
small { color: #555; }
tfoot td { font-weight: 700; }
.sign { display: flex; justify-content: space-between; margin-top: 28px; }
.store { break-after: page; padding-bottom: 12px; }
.store:last-child { break-after: auto; }
@media print { .no-print { display: none; } .print-page { padding: 0; } @page { size: A4; margin: 10mm; } }
</style>
