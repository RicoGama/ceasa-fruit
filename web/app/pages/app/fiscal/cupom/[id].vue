<script setup lang="ts">
import QRCode from 'qrcode'
import type { InvoiceReceipt } from '~/types'

// Cupom da NFC-e (DANFE NFC-e) para a impressora térmica de 80 mm:
// /app/fiscal/cupom/12            mostra, com o botão Imprimir
// /app/fiscal/cupom/12?print=1    imprime sozinho (a tela da nota abre num quadro escondido)
// /app/fiscal/cupom/12?auto=1     idem, mas só se a configuração mandar imprimir sozinho
// Os dados vêm do XML autorizado (ou do assinado, na contingência offline).
definePageMeta({ layout: false, permission: 'invoices.view' })
useHead({ title: 'Cupom NFC-e · CEASA Fruit' })

const route = useRoute()
const api = useApi()
const id = Number(route.params.id)
const { data: receipt, error } = await useAsyncData(`receipt-${id}`, async () => {
  const { data, error } = await api.GET('/invoices/{id}/receipt', { params: { path: { id } } })
  if (error) throw createError({ statusCode: 409, statusMessage: apiErrorSummary(error) })
  return data as InvoiceReceipt
})

const qr = ref('')
const copies = computed(() => Math.max(1, receipt.value?.copies ?? 1))
const when = (s: string) => new Date(s).toLocaleString('pt-BR', { day: '2-digit', month: '2-digit', year: 'numeric', hour: '2-digit', minute: '2-digit', second: '2-digit' })
const printNow = () => window.print()

onMounted(async () => {
  const r = receipt.value
  if (!r) return
  qr.value = await QRCode.toDataURL(r.qrCode, { margin: 0, width: 360, errorCorrectionLevel: 'M' })
  await nextTick()
  if (route.query.print === '1' || (route.query.auto === '1' && r.autoPrint)) printNow()
})
</script>

<template>
  <div class="receipt-page">
    <div class="no-print toolbar">
      <span>Cupom NFC-e · 80 mm · {{ copies }} {{ copies === 1 ? 'via' : 'vias' }}</span>
      <button type="button" data-testid="print-receipt" @click="printNow">
        Imprimir
      </button>
    </div>
    <p v-if="error" class="error">
      {{ error.statusMessage ?? 'Cupom indisponível' }}
    </p>
    <template v-if="receipt">
      <section v-for="c in copies" :key="c" class="receipt" data-testid="receipt">
        <header class="center">
          <p class="strong">
            {{ receipt.emitterName }}
          </p>
          <p>CNPJ {{ receipt.emitterDocument }} · IE {{ receipt.emitterIe }}</p>
          <p>{{ receipt.emitterAddress }}</p>
        </header>
        <p class="center line strong small">
          DANFE NFC-e - Documento Auxiliar da Nota Fiscal de Consumidor Eletrônica
        </p>
        <p v-if="receipt.environment === 'homologation'" class="center strong">
          EMITIDA EM AMBIENTE DE HOMOLOGAÇÃO - SEM VALOR FISCAL
        </p>
        <p v-if="receipt.offline" class="center strong" data-testid="receipt-offline">
          EMITIDA EM CONTINGÊNCIA<br>Pendente de autorização
        </p>

        <table class="items">
          <thead>
            <tr>
              <th>Código / Descrição</th>
              <th class="r">
                Qtde
              </th>
              <th class="r">
                Vl unit
              </th>
              <th class="r">
                Vl total
              </th>
            </tr>
          </thead>
          <tbody>
            <template v-for="(it, n) in receipt.items" :key="n">
              <tr>
                <td colspan="4">
                  {{ it.code }} {{ it.description }}
                </td>
              </tr>
              <tr>
                <td />
                <td class="r">
                  {{ it.quantity }} {{ it.unit }}
                </td>
                <td class="r">
                  {{ it.unitPrice }}
                </td>
                <td class="r">
                  {{ it.total }}
                </td>
              </tr>
            </template>
          </tbody>
        </table>

        <dl class="totals line">
          <dt>Qtde. total de itens</dt>
          <dd>{{ receipt.items.length }}</dd>
          <dt>Valor total R$</dt>
          <dd>{{ receipt.totalProducts }}</dd>
          <template v-if="receipt.discount !== '0,00'">
            <dt>Desconto R$</dt>
            <dd>{{ receipt.discount }}</dd>
          </template>
          <template v-if="receipt.freight && receipt.freight !== '0,00'">
            <dt>Frete R$</dt>
            <dd data-testid="receipt-freight">{{ receipt.freight }}</dd>
          </template>
          <dt class="strong">
            Valor a pagar R$
          </dt>
          <dd class="strong" data-testid="receipt-total">
            {{ receipt.total }}
          </dd>
          <dt class="small">
            FORMA DE PAGAMENTO
          </dt>
          <dd class="small">
            VALOR PAGO R$
          </dd>
          <template v-for="(p, n) in receipt.payments" :key="`p${n}`">
            <dt>{{ p.name }}</dt>
            <dd>{{ p.amount }}</dd>
          </template>
          <template v-if="receipt.change !== '0,00'">
            <dt>Troco R$</dt>
            <dd>{{ receipt.change }}</dd>
          </template>
        </dl>

        <div class="center line small">
          <p class="strong">
            Consulte pela Chave de Acesso em
          </p>
          <p>{{ receipt.consultUrl }}</p>
          <p class="key" data-testid="receipt-key">
            {{ receipt.accessKey }}
          </p>
        </div>

        <p class="center line">
          <template v-if="receipt.consumer">
            CONSUMIDOR - CPF/CNPJ {{ receipt.consumer.document }}<br>{{ receipt.consumer.name }}
          </template>
          <template v-else>
            CONSUMIDOR NÃO IDENTIFICADO
          </template>
        </p>

        <div class="center line">
          <p class="strong">
            NFC-e nº {{ receipt.number }} Série {{ receipt.series }} {{ when(receipt.issuedAt) }}
          </p>
          <p v-if="receipt.protocol">
            Protocolo de autorização: {{ receipt.protocol }}<br>
            Data de autorização: {{ receipt.authorizedAt ? when(receipt.authorizedAt) : '' }}
          </p>
          <p v-else-if="receipt.offline" class="strong">
            EMITIDA EM CONTINGÊNCIA - Pendente de autorização
          </p>
          <img v-if="qr" :src="qr" alt="QR Code de consulta da NFC-e" class="qr" data-testid="receipt-qr">
        </div>

        <p v-if="receipt.additionalInfo" class="center line small">
          {{ receipt.additionalInfo }}
        </p>
      </section>
    </template>
  </div>
</template>

<style scoped>
.receipt-page { font-family: ui-monospace, "SFMono-Regular", Menlo, Consolas, monospace; color: #000; background: #e5e7eb; min-height: 100vh; padding: 16px; }
.toolbar { display: flex; flex-wrap: wrap; gap: 12px; align-items: center; margin-bottom: 16px; font-size: 14px; font-family: system-ui, sans-serif; }
.toolbar button { padding: 6px 14px; border-radius: 6px; background: #111827; color: #fff; font-weight: 600; }
.error { font-family: system-ui, sans-serif; color: #b91c1c; }
/* 80 mm de papel; ~72 mm de área impressa. */
.receipt { width: 72mm; background: #fff; padding: 3mm 4mm; margin-bottom: 12px; font-size: 11px; line-height: 1.3; box-sizing: content-box; }
.receipt p { margin: 0; }
.center { text-align: center; }
.strong { font-weight: 700; }
.small { font-size: 10px; }
.line { border-top: 1px dashed #000; margin-top: 2mm !important; padding-top: 2mm; }
.items { width: 100%; border-collapse: collapse; margin-top: 2mm; border-top: 1px dashed #000; }
.items th { font-size: 10px; text-align: left; font-weight: 700; padding-top: 1mm; }
.items td { vertical-align: top; padding: 0; }
.r { text-align: right !important; white-space: nowrap; padding-left: 2mm !important; }
.totals { display: grid; grid-template-columns: 1fr auto; gap: 0 4mm; margin: 0; }
.totals dd { margin: 0; text-align: right; }
.key { font-size: 10.5px; word-spacing: -1px; margin-top: 1mm !important; }
.qr { width: 32mm; height: 32mm; margin: 2mm auto 0; display: block; }
@media print {
  @page { size: 80mm auto; margin: 0; }
  .receipt-page { background: none; padding: 0; }
  .no-print { display: none; }
  .receipt { margin: 0; page-break-after: always; break-after: page; }
  .receipt:last-child { page-break-after: auto; break-after: auto; }
}
</style>
