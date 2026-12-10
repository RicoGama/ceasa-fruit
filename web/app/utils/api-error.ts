import type { FormError } from '@nuxt/ui'
import type { ApiErrorModel } from '~/types'

// A API responde mensagens em inglês (código em inglês); aqui traduzimos as
// conhecidas para mostrar ao usuário. Mensagem desconhecida aparece como veio.
// Concorrência: a API recusa salvar por cima do que outra pessoa gravou
// (409, versão diferente) ou quando o registro está travado há tempo demais (503).
const STALE = 'this record was changed by someone else'
const BUSY = 'the record is busy, try again'

export function isStaleError(error: unknown): boolean {
  return (error as Partial<ApiErrorModel> | undefined)?.detail === STALE
}

const translations: Record<string, string> = {
  'invalid CPF or CNPJ': 'CPF ou CNPJ inválido',
  'a supplier with this document already exists': 'Já existe um fornecedor com este documento',
  'a registration with this document already exists': 'Já existe um cadastro com este documento',
  'an individual must have a CPF': 'Pessoa física precisa de CPF',
  'a company must have a CNPJ': 'Pessoa jurídica precisa de CNPJ',
  'invalid postal code': 'CEP inválido',
  'invalid phone': 'Telefone inválido',
  'pix key type is required': 'Informe o tipo da chave PIX',
  'pix key is required': 'Informe a chave PIX',
  'invalid pix key': 'Chave PIX inválida',
  'commission is required for consignment': 'Informe a comissão da consignação',
  'reason is required when blocked': 'Informe o motivo do bloqueio',
  'city not found': 'Município não encontrado',
  'invalid or expired token': 'Este link é inválido ou expirou. Peça um novo.',
  'supplier not found': 'Fornecedor não encontrado',
  'customer not found': 'Cliente não encontrado',
  'vehicle not found': 'Veículo não encontrado',
  'no connection to the server': 'Sem conexão com o servidor. Confira o Wi-Fi e tente de novo.',
  'this request is already being processed': 'Isso ainda está sendo gravado. Aguarde um instante e tente de novo.',
  'this operation was already recorded; reload to see the result': 'Isso já foi gravado. Recarregue a tela para ver o resultado.',
  'Idempotency-Key reused with a different request': 'Erro interno ao repetir o pedido. Recarregue a tela.',
  'CNPJ not found at the Federal Revenue': 'CNPJ não encontrado na Receita',
  'could not reach the Federal Revenue lookup': 'Não deu para consultar a Receita agora (sem internet?)',
  'driver not found': 'Motorista não encontrado',
  'a vehicle with this plate already exists': 'Já existe um veículo com esta placa',
  'this tracker is already in another vehicle': 'Este rastreador já está em outro veículo',
  'a driver with this CPF already exists': 'Já existe um motorista com este CPF',
  'invalid plate': 'Placa inválida',
  'invalid IMEI': 'IMEI inválido',
  'invalid date': 'Data inválida',
  'end must be after start': 'O fim precisa ser depois do início',
  'period longer than 48 hours': 'Período maior que 48 horas',
  'person not found': 'Cadastro não encontrado',
  'no registration with this document': 'Nenhum cadastro com este documento',
  'this person is already a customer': 'Este cadastro já é cliente',
  'this person is already a supplier': 'Este cadastro já é fornecedor',
  'version is required when reusing a person': 'Falta a versão do cadastro aproveitado',
  'email already registered': 'Este e-mail já está cadastrado',
  'invalid email or password': 'E-mail ou senha inválidos',
  'not allowed for your role': 'Seu perfil não tem permissão para isso',
  'you cannot deactivate your own user': 'Você não pode desativar o seu próprio usuário',
  'the system must keep at least one active admin': 'O sistema precisa de pelo menos um administrador ativo',
  'user is inactive': 'Este usuário está desativado',
  'user not found': 'Usuário não encontrado',
  'company not configured': 'Os dados da empresa ainda não foram cadastrados',
  // Certificado digital
  'wrong certificate password': 'Senha do certificado incorreta',
  'not a valid A1 certificate file (.pfx or .p12)': 'Este arquivo não é um certificado A1 (.pfx ou .p12)',
  'the file has no private key: export the certificate with the private key': 'O arquivo não tem a chave privada. Exporte o certificado marcando "exportar a chave privada".',
  'the private key does not belong to the certificate': 'A chave privada do arquivo não é deste certificado',
  'certificate has expired': 'Este certificado está vencido',
  'certificate is not valid yet': 'Este certificado ainda não começou a valer',
  'could not find a CNPJ in the certificate: it must be an e-CNPJ': 'Não há CNPJ neste certificado: ele precisa ser um e-CNPJ',
  'fill in the company CNPJ before sending the certificate': 'Preencha o CNPJ em Dados da empresa antes de enviar o certificado',
  'certificate CNPJ does not match the company CNPJ': 'O CNPJ do certificado não é o desta empresa',
  'secrets key not configured on the server (SECRETS_KEY)': 'O servidor ainda não está preparado para guardar o certificado (falta a SECRETS_KEY). Fale com o suporte.',
  'no certificate in use': 'Nenhum certificado em uso',
  'could not read the file': 'Não deu para ler o arquivo',
  // Lista de bancos
  'could not download the Central Bank list (no internet?)': 'Não deu para baixar a lista do Banco Central agora (sem internet?). O sistema segue com a lista que já tem.',
  'automatic update of the bank list is turned off on this server': 'A atualização da lista de bancos está desligada neste servidor',
  'financial institution not found': 'Instituição financeira não encontrada',
  // Contas bancárias
  'bank is required': 'Escolha o banco',
  'bank not found': 'Banco não encontrado na lista do Banco Central',
  'invalid branch': 'Agência inválida (só números, até 5)',
  'invalid branch digit': 'Dígito da agência inválido',
  'invalid account number': 'Número da conta inválido',
  'invalid account digit': 'Dígito da conta inválido',
  'only one main bank account': 'Só uma conta pode ser a principal',
  'bank account not found': 'Conta bancária não encontrada (recarregue a tela)',
  'boleto settings are only for company accounts': 'Boleto só nas contas da empresa',
  'at most 10 bank accounts': 'Máximo de 10 contas bancárias',
  // Condições de pagamento
  'payment term not found': 'Condição de pagamento não encontrada',
  'payment term is inactive': 'Esta condição de pagamento está inativa',
  'a payment term with this name already exists': 'Já existe uma condição com este nome',
  'a payment term with these days already exists': 'Já existe uma condição com estes prazos',
  'at least one installment': 'Informe pelo menos uma parcela',
  'at most 24 installments': 'Máximo de 24 parcelas',
  'days must be between 0 and 730': 'Os prazos vão de 0 a 730 dias',
  'each installment must be due after the previous one': 'Cada parcela precisa vencer depois da anterior (em ordem, sem repetir)',
  'invalid amount': 'Valor inválido',
  // Cheques
  'check not found': 'Cheque não encontrado',
  'this check is already registered (same bank, branch, account and number)': 'Este cheque já está cadastrado (mesmo banco, agência, conta e número)',
  'invalid check number': 'Número do cheque inválido',
  'amount must be positive': 'O valor precisa ser maior que zero',
  '"good for" date cannot be before the issue date': 'O "bom para" não pode ser antes da emissão',
  'inform the account holder (issuer)': 'Informe o emitente (titular da conta)',
  'choose the company account the check is from': 'Escolha a conta da empresa de onde sai o cheque',
  'company bank account not found': 'Conta da empresa não encontrada',
  'the check already has movements; its data can no longer be changed': 'O cheque já foi movimentado: os dados não podem mais ser mudados',
  'this movement is not possible in the check\'s current status': 'Isso não é possível na situação atual do cheque',
  'date cannot be in the future': 'A data não pode ser no futuro',
  'date cannot be before the issue date': 'A data não pode ser antes da emissão do cheque',
  'choose the account to deposit into': 'Escolha a conta onde depositar',
  'choose the supplier': 'Escolha o fornecedor',
  'choose the return reason (alínea)': 'Escolha a alínea da devolução',
  'unknown return reason': 'Alínea desconhecida',
  'describe the return reason': 'Descreva o motivo da devolução nas observações',
  // Vendas
  'sale not found': 'Venda não encontrada',
  'only a draft invoice can be transmitted': 'Só um rascunho pode ser transmitido',
  'the job queue is not configured': 'A fila de envio não está ligada no servidor',
  'only an authorized invoice accepts this': 'Só uma nota autorizada aceita isso',
  'the correction letter is only for NF-e (model 55)': 'A carta de correção é só para NF-e (modelo 55)',
  'this invoice already has 20 correction letters': 'Esta nota já tem 20 cartas de correção',
  'the invoice has no authorized XML': 'A nota não tem XML autorizado',
  'the invoice has no authorized XML to print': 'A nota não tem XML autorizado para imprimir',
  'the NFC-e prints the receipt, not the A4 DANFE': 'A NFC-e imprime o cupom, não o DANFE A4',
  'only an authorized NFC-e (or one in offline contingency) prints the receipt': 'Só a NFC-e autorizada (ou em contingência) imprime o cupom',
  'only an authorized invoice can be emailed': 'Só a nota autorizada pode ir por e-mail',
  'the customer has no email: inform one': 'O cliente não tem e-mail: informe um',
  'invalid email': 'E-mail inválido',
  'only an invoice waiting for SEFAZ can go to contingency': 'Só a nota esperando a SEFAZ pode ir para a contingência',
  'the invoice is already in contingency': 'A nota já está em contingência',
  'the invoice has no number yet': 'A nota ainda não tem número',
  'the reason must have at least 15 characters': 'A justificativa precisa de pelo menos 15 caracteres',
  'no fiscal XML in this period': 'Nenhum XML fiscal nesse período',
  'the last day must not be before the first': 'O último dia não pode ser antes do primeiro',
  'at most one year at a time': 'No máximo um ano por vez',
  'some of these numbers were already sent to SEFAZ': 'Alguns desses números já foram para a SEFAZ',
  'SEFAZ did not answer: try again in a few minutes': 'A SEFAZ não respondeu. Tente de novo em alguns minutos',
  'no SEFAZ address for the company state': 'O estado da empresa ainda não tem endereço da SEFAZ no sistema',
  'the invoice is being sent to SEFAZ': 'A nota está sendo enviada à SEFAZ',
  'the sale has an invoice at SEFAZ; cancel the invoice first': 'A venda tem nota na SEFAZ: cancele a nota antes',
  'the text must have at least 15 characters': 'O texto precisa de pelo menos 15 caracteres',
  'at most 10000 numbers at a time': 'No máximo 10.000 números de uma vez',
  'the last number must not be below the first': 'O último número não pode ser menor que o primeiro',
  'this product is not Faisão Select eligible': 'Este produto não é elegível à Faisão Select',
  'say why': 'Diga o motivo',
  'only pallets of a customer go with a sale': 'Só pallet de cliente vai junto com uma venda',
  'the sale has no customer': 'A venda não tem cliente',
  'the sale is of another customer': 'A venda é de outro cliente',
  'choose the customer or supplier': 'Escolha o cliente ou o fornecedor',
  'this is not a customer': 'Este cadastro não é de cliente',
  'this is not a supplier': 'Este cadastro não é de fornecedor',
  'this movement was already cancelled': 'Este lançamento já foi cancelado',
  'movement not found': 'Lançamento não encontrado',
  'choose the customer (only counter sales can be without one)': 'Escolha o cliente (só a venda de balcão pode ser sem cliente)',
  'a delivery needs a registered customer': 'Para entregar, o cliente precisa estar cadastrado',
  'this customer is blocked': 'Este cliente está bloqueado: não pode comprar',
  'this customer is inactive': 'Este cliente está inativo',
  'this product is inactive': 'Este produto está inativo',
  'this product is not sold by kg': 'Este produto não é vendido a quilo',
  'this product has no average weight: it cannot be sold by kg': 'O produto não tem peso médio cadastrado: não dá para vender a quilo',
  'packaging not found for this product': 'Embalagem não encontrada para este produto',
  'packaging is required only when selling by packaging': 'Escolha a embalagem (só quando vende por embalagem)',
  'item discount is higher than the item value': 'O desconto é maior que o valor do item',
  'quantity must be positive': 'A quantidade precisa ser maior que zero',
  'price cannot be negative': 'O preço não pode ser negativo',
  'discount cannot be negative': 'O desconto não pode ser negativo',
  'installments must be in date order': 'As parcelas precisam estar em ordem de vencimento',
  'a sale with zero total has no installments': 'Venda com total zero não tem parcelas',
  'only a counter sale picked up now can be created as delivered': 'Só a venda de balcão retirada na hora já sai como entregue',
  'the sale was already separated, delivered or cancelled; it can no longer be changed': 'A venda já foi separada, entregue ou cancelada: não dá mais para alterar',
  'this action is not possible in the sale\'s current status': 'Isso não é possível na situação atual da venda',
  'a delivered sale cannot be cancelled; register a return instead': 'Venda entregue não se cancela: registre uma devolução',
  'tell why the sale is being cancelled': 'Diga por que a venda está sendo cancelada',
  'must be between 0 and 100': 'Entre 0 e 100',
  // Preços
  'price table not found': 'Tabela de preço não encontrada',
  'price table is inactive': 'Esta tabela de preço está inativa',
  'a price table with this name already exists': 'Já existe uma tabela de preço com este nome',
  'this product and unit are already in the table': 'Este produto e unidade já estão na tabela',
  'must be between -100 and 100': 'Entre -100 e 100',
  'not found': 'Não encontrado',
  // Contas a receber e caixa
  'installment not found': 'Parcela não encontrada',
  'the sale was cancelled': 'A venda foi cancelada',
  'this installment is already paid': 'Esta parcela já está quitada',
  'open your cash register first': 'Abra o seu caixa antes de receber',
  'at the cash register, receipts are always today': 'No caixa, o recebimento é sempre de hoje',
  'inform the check': 'Informe o cheque',
  'a check was informed but the method is not check': 'Foi informado um cheque, mas a forma não é cheque',
  'this check cannot pay installments in its current status': 'Este cheque não pode pagar parcelas na situação atual',
  'the check is smaller than the amount received': 'O cheque é menor que o valor recebido',
  'receipt not found': 'Recebimento não encontrado',
  'this receipt was already reversed': 'Este recebimento já foi estornado',
  'you can only reverse receipts of your own open cash register': 'Você só pode estornar recebimentos do seu caixa aberto',
  'your cash register is already open': 'Seu caixa já está aberto',
  'choose the counter': 'Escolha o balcão',
  'counter not found or inactive': 'Balcão não encontrado ou desativado',
  'counter not found': 'Balcão não encontrado',
  'this counter already has an open cash register; close it first': 'Este balcão já tem um caixa aberto: feche-o antes',
  'this counter has an open cash register; close it first': 'Este balcão está com o caixa aberto: feche-o antes de desativar',
  'there is already a counter with this name': 'Já existe um balcão com esse nome',
  'the counter was changed by someone else; reload': 'Outra pessoa alterou este balcão: recarregue a tela',
  'late fee and interest cannot be negative': 'Multa e juros não podem ser negativos',
  'late fee and interest only after the due date': 'Multa e juros só depois do vencimento',
  'the late fee must be between 0 and 100%': 'A multa precisa ficar entre 0 e 100%',
  'the daily interest cannot be negative': 'Os juros por dia não podem ser negativos',
  'inform the name': 'Informe o nome',
  'cash session not found': 'Caixa não encontrado',
  'this cash register is not yours': 'Este caixa não é seu',
  'this cash register is closed': 'Este caixa já foi fechado',
  'there is not this much cash in the drawer': 'Não há tanto dinheiro na gaveta',
  'amount cannot be negative': 'O valor não pode ser negativo',
  'only finance or a manager can change the credit limit': 'Só o financeiro ou o gerente mudam o limite de crédito',
  'this check paid installments of a sale; reverse those receipts first': 'Este cheque pagou parcelas de uma venda: estorne esses recebimentos antes',
  // Estoque por lote
  'inform the consignment commission': 'Informe a comissão da consignação',
  'weight must be positive': 'O peso precisa ser maior que zero',
  'cost cannot be negative': 'O custo não pode ser negativo',
  'quantity cannot be negative': 'A quantidade não pode ser negativa',
  // Boxes
  'the destination must be another box': 'O destino precisa ser outro box',
  'inform the lot or the product': 'Informe o lote ou o produto',
  'lot not found': 'Lote não encontrado',
  'the transfer is no longer in transit': 'A transferência não está mais em trânsito',
  'item not in this transfer': 'Item não é desta transferência',
  'stock location not found in the destination box': 'Local não encontrado no box de destino',
  'the destination box has no default location': 'O box de destino não tem local padrão',
  'tell why the transfer is cancelled': 'Diga o motivo do cancelamento',
  'the box has transfers in transit: receive or cancel them first': 'O box tem transferências em trânsito: receba ou cancele antes',
  'transfer not found': 'Transferência não encontrada',
  'box not found or inactive': 'Box não encontrado ou inativo',
  'box not found': 'Box não encontrado',
  'a box with this name already exists': 'Já existe um box com esse nome',
  'there must always be a main box: mark another one as main first': 'Sempre há um box principal: marque outro como principal antes',
  'the main box cannot be deactivated: mark another one as main first': 'O box principal não pode ser desativado: marque outro como principal antes',
  'the box still has stock: transfer or write off its lots first': 'O box ainda tem estoque: transfira ou dê baixa nos lotes antes',
  'the box has sales in progress: deliver or cancel them first': 'O box tem vendas em andamento: entregue ou cancele antes',
  'the box has a cash session open: close it first': 'O box tem caixa aberto: feche antes',
  'the location has stock: move its lots before changing its box': 'O local tem estoque: mude os lotes de local antes de trocar o box',
  'the location is in another box: goods change box by a transfer': 'Esse local é de outro box: a mercadoria muda de box por transferência',
  'stock location not found in this box': 'Local de estoque não encontrado neste box',
  // Locais de estoque
  'stock location not found': 'Local de estoque não encontrado',
  'a location with this name already exists': 'Já existe um local com este nome',
  'this product is already on the site': 'Este produto já está no catálogo do site',
  'this lot is already Faisão Select': 'Este lote já é Faisão Select',
  'a card machine with this name already exists': 'Já existe uma maquininha com este nome',
  'this card machine has no fee for this modality': 'Esta maquininha não tem taxa para essa modalidade',
  'choose the card machine': 'Escolha a maquininha do cartão',
  'Pix on the card machine is received as Pix': 'Pix pela maquininha: escolha a forma Pix',
  'a Pix receipt can only use the Pix modality': 'No Pix, a maquininha só pode ser na modalidade Pix',
  'a card machine was informed but the method is not card': 'Maquininha informada, mas a forma não é cartão',
  'period too long (max 800 days)': 'Período longo demais (até 800 dias)',
  'debit and Pix are always 1 installment': 'Débito e Pix são sempre em 1 vez',
  'fee must be between 0% and 100%': 'A taxa vai de 0 a 99,99%',
  'this fee is repeated': 'Taxa repetida',
  'this lot is not Faisão Select': 'Este lote não é Faisão Select',
  'this product is not eligible for Faisão Select': 'Este produto não está marcado como elegível à Faisão Select (veja o cadastro do produto)',
  'the site address is not configured (SITE_URL, SITE_TOKEN)': 'O endereço do site não está configurado no servidor (SITE_URL e SITE_TOKEN)',
  'highest temperature must be above the lowest': 'A temperatura máxima precisa ser maior que a mínima',
  'there must always be a default location: mark another one as default first': 'Sempre há um local padrão: marque outro como padrão primeiro',
  'the default location cannot be deactivated: mark another one as default first': 'O local padrão não pode ser inativado: marque outro como padrão primeiro',
  'invalid CNPJ': 'CNPJ inválido',
  'validation failed': 'Verifique os campos destacados',
  [STALE]: 'Outra pessoa salvou este registro enquanto você editava',
  [BUSY]: 'Outra pessoa está gravando este registro agora. Tente de novo em instantes.',
  'authentication required': 'Sua sessão expirou. Entre de novo.',
  'invalid CPF': 'CPF inválido',
  'product not found': 'Produto não encontrado',
  'product is inactive': 'Produto desativado',
  'role not found': 'Papel não encontrado',
  'the administrator role cannot be changed': 'O papel Administrador é do sistema e não pode ser alterado',
  'role has users; move them to another role first': 'Este papel tem usuários. Mude-os para outro papel antes de excluir.',
  'a role with this name already exists': 'Já existe um papel com este nome',
  'a product with this code already exists': 'Já existe um produto com este código',
  'a product with this name, variety and grade already exists': 'Já existe um produto com este nome, variedade e classificação',
  'NCM must have 8 digits': 'O NCM tem 8 dígitos',
  'weight must be greater than zero': 'O peso precisa ser maior que zero',
  'average weight is required to sell by weight': 'Informe o peso médio para vender a quilo',
  'packaging name is required': 'Informe o nome da embalagem',
  'duplicate packaging name': 'Já existe uma embalagem com este nome',
  'quantity must be greater than zero': 'A quantidade precisa ser maior que zero',
  'packaging does not belong to this product': 'Embalagem inválida para este produto',
  'invalid document': 'Documento inválido',
  'invalid length': 'Tamanho inválido',
  'commission over 100': 'A comissão não pode passar de 100%',
  'commission must be between 0 and 100': 'A comissão deve ficar entre 0% e 100%',
  'the sale already has an authorized invoice': 'A venda já tem nota autorizada',
  'this email already has access to the customer portal': 'Este e-mail já tem acesso à área do cliente',
  'purchase not found': 'Compra não encontrada',
  'order not found': 'Pedido não encontrado',
  'web order not found': 'Pedido do site não encontrado',
  'the order was already accepted': 'O pedido já foi confirmado',
  'the order was already rejected': 'O pedido já foi recusado',
  'the order was already cancelled': 'O pedido já foi cancelado',
  'the sale must be for the customer of the web order': 'A venda tem de ser para o cliente do pedido do site',
  'product not available for orders': 'Produto indisponível para pedido',
  'the date cannot be in the past': 'A data não pode ser no passado',
  'web orders are not enabled': 'Pedidos do site não estão ligados neste servidor',
  'the login is disabled': 'O acesso está desativado: reative antes de reenviar',
  'email sending is not configured': 'O envio de e-mails não está configurado no servidor',
  'only a draft invoice can be prepared': 'Só dá para montar o XML de um rascunho',
  'the invoice has pending issues': 'A nota tem pendências: corrija antes de montar o XML',
  'the sale changed after the draft: redo the draft': 'A venda mudou depois do rascunho: refaça o rascunho',
  'the company city has no state code': 'O município da empresa está sem estado',
  'the invoice has a tax situation not supported yet': 'A nota tem um CST que o sistema ainda não emite',
  'no digital certificate configured': 'Envie o certificado digital A1 da empresa',
  'the digital certificate expired': 'O certificado digital venceu: envie o novo',
  'the certificate was stored with another SECRETS_KEY: send it again': 'O certificado foi gravado com outra chave do servidor: envie de novo',
  'the address must start with http:// or https://': 'O endereço deve começar com http:// ou https://',
  'a tax group with this name already exists': 'Já existe um grupo fiscal com esse nome',
  'CFOP must start with 5 inside the state and 6 for other states': 'O CFOP começa com 5 dentro do estado e com 6 para outro estado',
  'only one rule per destination': 'Só uma regra por destino',
  'rates must be between 0 and 100': 'As alíquotas devem ficar entre 0% e 100%',
  'inform the CSC id (up to 6 digits)': 'Informe o id do CSC (até 6 dígitos)',
  'NF-e needs a registered customer': 'A NF-e precisa de um cliente cadastrado',
  'NFC-e is only for a consumer buying in person, in the same state': 'A NFC-e é só para consumidor comprando no balcão, no mesmo estado',
  'tax group not found': 'Grupo fiscal não encontrado',
  'secrets key not configured': 'O servidor está sem a SECRETS_KEY: não dá para guardar o CSC',
}

// Mensagens de validação automáticas da API (Huma), que trazem números ou
// nomes no meio. Cada regra vira um texto em português.
const patterns: [RegExp, (...m: string[]) => string][] = [
  [/^expected required property \S+ to be present$/, () => 'Campo obrigatório'],
  [/^expected length >= (\d+)$/, n => `Use pelo menos ${n} caracteres`],
  [/^expected length <= (\d+)$/, n => `Use no máximo ${n} caracteres`],
  [/^expected number >= (\S+)$/, n => `O valor mínimo é ${n}`],
  [/^expected number <= (\S+)$/, n => `O valor máximo é ${n}`],
  [/^expected array length >= (\d+)$/, n => `Adicione pelo menos ${n} item(ns)`],
  [/^expected value to be one of/, () => 'Escolha uma das opções'],
  [/^expected string to match pattern/, () => 'Número inválido'],
  [/decimal|decimal places|out of range/, () => 'Número inválido'],
  [/email/i, () => 'E-mail inválido'],
  [/^expected (string|number|integer|boolean|object|array)/, () => 'Valor inválido'],
  [/^unexpected property/, () => 'Campo não reconhecido'],
  [/^discount above your limit of (\S+)$/, n => `Desconto acima do seu limite de ${n}`],
  [/^amount above what is left to receive \((\S+)\)$/, a => `Valor acima do que falta receber (${brl(a)})`],
  [/^the check has only (\S+) left to use$/, a => `Sobra só ${brl(a)} deste cheque`],
  [/^the customer has overdue installments \((\S+)\): sell for cash or ask a manager$/, a => `O cliente tem ${brl(a)} vencido: venda à vista ou peça a liberação do gerente`],
  [/^lot (\S+) is conventional, but the item is Faisão Select$/, a => `O lote ${a} é convencional, mas o item é Faisão Select`],
  [/^lot (\S+) is Faisão Select, but the item is conventional$/, a => `O lote ${a} é Faisão Select, mas o item é convencional`],
  [/^SEFAZ: (.+)$/, a => `SEFAZ: ${a}`],
  [/^the rejected invoice took number (\d+): inutilize it before changing the model$/, n => `A nota rejeitada ficou com o número ${n}: inutilize-o antes de trocar o modelo`],
  [/^the sale's rejected invoice took number (\d+); inutilize it first$/, n => `A nota rejeitada desta venda ficou com o número ${n}: inutilize-o antes`],
  [/^over the customer's credit limit: available (\S+), this sale on credit (\S+)$/, (a, b) => `Acima do limite de crédito do cliente: disponível ${brl(a)}, esta venda a prazo ${brl(b)}`],
  [/^the sale already has receipts; reverse them before it can be (changed|cancelled)$/, w => `A venda já tem recebimento: estorne antes de ${w === 'changed' ? 'alterar' : 'cancelar'}`],
  [/^the lot has only (\S+) left$/, a => `O lote só tem ${a}`],
  [/^check all the Select criteria: (.*)$/s, c => `Confira todos os critérios da ficha: falta ${c}`],
  [/^could not reach the site: (.*)$/s, () => 'Não deu para falar com o site agora (sem internet ou o site fora do ar). O sistema tenta de novo sozinho.'],
  [/^lot (L\d+) is not of this product or has no balance$/, c => `O lote ${c} não é deste produto ou está sem saldo`],
  [/^lot (L\d+) is in another box \((.+)\)$/, (c, b) => `O lote ${c} está em outro box (${b})`],
  [/^lot (L\d+) has only (.+)$/, (c, q) => `O lote ${c} tem só ${q}`],
  [/^this box has only (.+) of this product$/, q => `Este box tem só ${q} desse produto`],
  [/^between 0 and (.+) \(what was sent\)$/, q => `Entre 0 e ${q} (o que foi enviado)`],
  [/^number (\d+) was already used$/, n => `O número ${n} já foi usado: escolha um maior`],
  [/^installments add up to (\S+) but the sale total is (\S+)$/, (a, b) => `As parcelas somam ${brl(a)}, mas o total da venda é ${brl(b)}`],
]

// Nada da API chega em inglês na tela: o que não estiver traduzido vira um
// texto genérico (e o original vai para o console, para a gente traduzir).
const fallback = 'Não foi possível concluir a operação. Tente novamente.'

export function translateApiMessage(message?: string | null): string {
  if (!message) return fallback
  const known = translations[message]
  if (known) return known
  for (const [re, text] of patterns) {
    const m = message.match(re)
    if (m) return text(...m.slice(1))
  }
  console.warn('[api] mensagem sem tradução:', message)
  return fallback
}

// Mensagem principal de um erro da API (formato RFC 9457 do Huma).
export function apiErrorMessage(error: unknown): string {
  const e = error as Partial<ApiErrorModel> | undefined
  // Login bloqueado por excesso de tentativas: a API diz em quantos minutos.
  if (e?.detail === 'too many login attempts') {
    const minutes = Number(e.errors?.[0]?.value)
    const wait = minutes > 1 ? `${minutes} minutos` : '1 minuto'
    return `Muitas tentativas sem sucesso. Por segurança, o acesso foi bloqueado por alguns minutos: tente de novo em ${wait}.`
  }
  return translateApiMessage(e?.detail)
}

// Converte os erros de validação da API ("body.document") em erros de
// campo do UForm ("document"), para destacar o campo certo na tela.
export function apiFieldErrors(error: unknown): FormError[] {
  const e = error as Partial<ApiErrorModel> | undefined
  return (e?.errors ?? [])
    .filter(err => err.location?.startsWith('body.'))
    .map(err => ({
      // "body.contacts[1].name" -> "contacts.1.name" (o formato de caminho do UForm)
      name: err.location!.slice('body.'.length).replace(/\[(\d+)\]/g, '.$1')
        // na tela o banco da conta é o campo "bank" (o objeto escolhido), na API é o ISPB
        .replace(/^(bankAccounts\.\d+)\.ispb$/, '$1.bank'),
      message: translateApiMessage(err.message),
    }))
}

function brl(s: string) {
  return Number(s).toLocaleString('pt-BR', { style: 'currency', currency: 'BRL' })
}

// Para telas sem UForm (o erro vai num aviso): a mensagem do primeiro campo
// recusado, que diz mais que "Verifique os campos destacados".
export function apiErrorSummary(error: unknown): string {
  return apiFieldErrors(error)[0]?.message ?? apiErrorMessage(error)
}
