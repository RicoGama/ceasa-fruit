// Guias da página Conteúdos. Guia novo: acrescente aqui. Sem "sections", o
// guia aparece na lista com "Ler guia" em breve (ainda sem página).
export interface Guide {
  slug: string
  kicker: string
  title: string
  image: string
  alt: string
  lead?: string
  sections?: { title: string, text: string }[]
}

export const guides: Guide[] = [
  {
    slug: 'como-organizar-uma-cotacao-de-frutas',
    kicker: 'Guia para compradores',
    title: 'Como organizar uma cotação de frutas',
    image: '/site/frutas-caixotes.webp',
    alt: 'Caixas com laranjas, peras, maçãs e uvas',
    lead: 'Uma solicitação mais clara ajuda o comprador e o fornecedor a comparar propostas com menos retrabalho.',
    sections: [
      { title: 'Comece pelo produto', text: 'Informe o nome, a variedade desejada e a finalidade de compra. Se o padrão for importante, descreva calibre, maturação e apresentação.' },
      { title: 'Defina a unidade', text: 'Compare propostas na mesma unidade. Uma caixa pode ter pesos e padrões diferentes de outra apresentação.' },
      { title: 'Conte sobre a operação', text: 'Indique região de entrega, volume estimado e frequência. Pergunte como frete e condição de pagamento entram na proposta.' },
      { title: 'Registre a condição vigente', text: 'Confirme preço, disponibilidade, validade e especificações antes de fechar o pedido. A cotação comercial deve registrar o acordo.' },
    ],
  },
  {
    slug: 'o-que-observar-na-selecao-dos-produtos',
    kicker: 'Guia para compradores',
    title: 'O que observar na seleção dos produtos',
    image: '/site/frutas-caixotes.webp',
    alt: 'Frutas selecionadas em caixotes',
    lead: 'A aparência é um dos critérios. Uma seleção precisa considerar também a finalidade de compra e a conservação.',
    sections: [
      { title: 'Variedade e finalidade', text: 'O produto precisa fazer sentido para o público e para o uso que o varejo ou o cliente fará dele.' },
      { title: 'Calibre e maturação', text: 'Defina faixas e tolerâncias por produto. Itens diferentes exigem critérios próprios, sem um padrão universal para todas as frutas.' },
      { title: 'Apresentação e proteção', text: 'A embalagem deve proteger o produto e permitir uma identificação clara. O formato precisa funcionar na entrega e na exposição.' },
      { title: 'Proposta alinhada', text: 'Registre o que o comprador espera e o que o fornecedor pode oferecer. Use o piloto para avaliar aceitação, giro e ocorrências.' },
    ],
  },
]

// Endereço da página do guia (só quando já tem texto).
export const guideLink = (g: Guide) => (g.sections?.length ? `/conteudos/${g.slug}` : undefined)
