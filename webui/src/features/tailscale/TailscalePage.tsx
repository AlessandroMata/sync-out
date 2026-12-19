import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Copy, Download, X } from "lucide-react";
import { useState } from "react";
import { Badge } from "../../components/ui/Badge";
import { Button } from "../../components/ui/Button";
import { Card } from "../../components/ui/Card";
import { Input } from "../../components/ui/Input";
import { ToastContainer } from "../../components/ui/Toast";
import { useToast } from "../../hooks/useToast";
import { formatApiErrorMessage } from "../../lib/error-message";
import {
  aprovarTailscaleMaquina,
  baixarTailscaleInstalador,
  criarTailscaleChave,
  criarTailscaleInstalador,
  expirarTailscaleChave,
  expirarTailscaleMaquina,
  listTailscaleChaves,
  listTailscaleHistorico,
  listTailscaleInstaladores,
  listTailscaleMachines,
  removerTailscaleMaquina,
  renomearTailscaleMaquina,
  setTailscaleMachineEgress,
  type CriarChaveResp,
  type SistemaOperacional,
  type TailscaleMachine,
} from "./api";

type Aba = "maquinas" | "chaves" | "aprovar" | "historico";

const ABAS: { key: Aba; label: string }[] = [
  { key: "maquinas", label: "Máquinas" },
  { key: "chaves", label: "Chaves de convite" },
  { key: "aprovar", label: "Aprovar máquina" },
  { key: "historico", label: "Histórico" },
];

const SISTEMAS: { key: SistemaOperacional; label: string; como: string }[] = [
  { key: "linux", label: "Linux", como: "No Terminal, na pasta do arquivo: sudo bash sync-out-node-NOME.sh" },
  { key: "deb", label: "Linux (.deb)", como: "Dê dois cliques no arquivo (Central de Programas) ou rode: sudo apt install ./sync-out-node-NOME.deb" },
  { key: "windows", label: "Windows", como: "Dê dois cliques no arquivo .bat e responda Sim quando o Windows pedir permissão de administrador." },
  {
    key: "macos",
    label: "macOS",
    como: "Dê dois cliques no arquivo .command (se o Mac bloquear, rode no Terminal: bash ~/Downloads/sync-out-node-NOME.command). Ele pede a senha do Mac.",
  },
];

const ESTADOS: Record<string, string> = {
  aguardando_instalacao: "aguardando instalação",
  conectado: "conectado",
  saida_no_ar: "saída no ar",
  expirado: "link expirado",
};

const ACOES: Record<string, string> = {
  criar_chave: "Chave criada",
  expirar_chave: "Chave revogada",
  aprovar: "Máquina aprovada",
  renomear: "Máquina renomeada",
  expirar: "Máquina expirada",
  remover: "Máquina removida",
  tags: "Tags alteradas",
  adicionar_node: "Node adicionado",
  auto_saida: "Saída ligada automaticamente",
  saida_off: "Saída desligada",
};

const t = (s: string) => s;
const data = (v?: string | number) => (v ? new Date(typeof v === "number" ? v * 1000 : v).toLocaleString("pt-BR") : "-");
const linha = { display: "flex", gap: 8, flexWrap: "wrap" } as const;
const coluna = { display: "flex", flexDirection: "column", gap: 12 } as const;

function Modal({ titulo, onClose, children }: { titulo: string; onClose: () => void; children: React.ReactNode }) {
  return (
    <div className="modal-overlay" role="dialog" aria-modal="true">
      <Card className="modal-card" style={{ maxWidth: 560 }}>
        <div className="modal-header">
          <h3>{titulo}</h3>
          <Button variant="ghost" size="sm" onClick={onClose} aria-label="Fechar">
            <X size={16} />
          </Button>
        </div>
        <div style={coluna}>{children}</div>
      </Card>
    </div>
  );
}

function Campo({ rotulo, children }: { rotulo: string; children: React.ReactNode }) {
  return (
    <label style={{ display: "flex", flexDirection: "column", gap: 4 }}>
      <span>{rotulo}</span>
      {children}
    </label>
  );
}

export function TailscalePage() {
  const queryClient = useQueryClient();
  const { toasts, showToast, dismissToast } = useToast();
  const [aba, setAba] = useState<Aba>("maquinas");
  const [addNode, setAddNode] = useState(false);
  const [gerarChave, setGerarChave] = useState(false);
  const [acao, setAcao] = useState<{ tipo: "renomear" | "remover"; m: TailscaleMachine } | null>(null);

  const erro = (e: unknown) => showToast("error", formatApiErrorMessage(e, t));
  const refresh = () => queryClient.invalidateQueries({ queryKey: ["tailscale"] });
  const copiar = (texto: string) =>
    navigator.clipboard.writeText(texto).then(
      () => showToast("success", "Copiado."),
      () => showToast("error", "Não consegui copiar."),
    );

  const maquinas = useQuery({ queryKey: ["tailscale", "maquinas"], queryFn: listTailscaleMachines, refetchInterval: 15000 });
  const instaladores = useQuery({ queryKey: ["tailscale", "instaladores"], queryFn: listTailscaleInstaladores, refetchInterval: 5000 });
  const chaves = useQuery({ queryKey: ["tailscale", "chaves"], queryFn: listTailscaleChaves, enabled: aba === "chaves" });
  const historico = useQuery({ queryKey: ["tailscale", "historico"], queryFn: listTailscaleHistorico, enabled: aba === "historico" });

  const saida = useMutation({
    mutationFn: (v: { nome: string; usar: boolean }) => setTailscaleMachineEgress(v.nome, v.usar),
    onSuccess: refresh,
    onError: erro,
  });
  const expirarMaquina = useMutation({ mutationFn: expirarTailscaleMaquina, onSuccess: refresh, onError: erro });
  const revogar = useMutation({ mutationFn: expirarTailscaleChave, onSuccess: refresh, onError: erro });

  return (
    <section className="platform-page">
      <header className="module-header">
        <div>
          <h2>Máquinas Tailscale</h2>
          <p className="module-description">Nodes residenciais: adicione, aprove e use como saída.</p>
        </div>
        <Button onClick={() => setAddNode(true)}>Adicionar node</Button>
      </header>

      <div className="segmented-control platform-detail-tabs" role="tablist" aria-label="Seções">
        {ABAS.map((a) => (
          <button
            key={a.key}
            type="button"
            role="tab"
            aria-selected={aba === a.key}
            className="segmented-control-option platform-detail-tab"
            onClick={() => setAba(a.key)}
          >
            <span>{a.label}</span>
          </button>
        ))}
      </div>

      {aba === "maquinas" ? (
        <>
          {(instaladores.data ?? []).length > 0 ? (
            <Card>
              <h3>Nodes adicionados pelo instalador</h3>
              <table className="data-table">
                <thead>
                  <tr>
                    <th>Nome</th>
                    <th>Situação</th>
                    <th>Tailscale IP</th>
                    <th>Link</th>
                  </tr>
                </thead>
                <tbody>
                  {(instaladores.data ?? []).map((i) => (
                    <tr key={i.id}>
                      <td>{i.nome}</td>
                      <td>
                        <Badge variant={i.estado === "saida_no_ar" ? "success" : i.estado === "expirado" ? "danger" : "warning"}>
                          {i.estado === "saida_no_ar" ? `saída no ar (IP ${i.ip_publico})` : ESTADOS[i.estado]}
                        </Badge>
                      </td>
                      <td>{i.ip ?? "-"}</td>
                      <td>{i.baixavel ? `válido até ${data(i.expira_em)}` : "-"}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </Card>
          ) : null}
          <Card>
            {maquinas.isError ? <p>{formatApiErrorMessage(maquinas.error, t)}</p> : null}
            <table className="data-table">
              <thead>
                <tr>
                  <th>Máquina</th>
                  <th>Tailscale IP</th>
                  <th>Online</th>
                  <th>Visto por último</th>
                  <th>IP público da saída</th>
                  <th>Usar como saída</th>
                  <th>Ações</th>
                </tr>
              </thead>
              <tbody>
                {(maquinas.data ?? []).map((m) => (
                  <tr key={m.id || m.nome}>
                    <td>{m.nome}</td>
                    <td>{m.ip}</td>
                    <td>
                      <span aria-label={m.online ? "online" : "offline"} style={{ color: m.online ? "#16a34a" : "#9ca3af" }}>
                        ●
                      </span>
                    </td>
                    <td>{data(m.last_seen)}</td>
                    <td>{m.usar_como_saida ? m.ip_publico || "—" : "-"}</td>
                    <td>
                      <input
                        type="checkbox"
                        checked={m.usar_como_saida}
                        disabled={saida.isPending}
                        aria-label={`Usar ${m.nome} como saída`}
                        onChange={(e) => saida.mutate({ nome: m.nome, usar: e.target.checked })}
                      />
                    </td>
                    <td>
                      <div style={linha}>
                        <Button size="sm" variant="secondary" onClick={() => setAcao({ tipo: "renomear", m })}>
                          Renomear
                        </Button>
                        <Button
                          size="sm"
                          variant="secondary"
                          disabled={expirarMaquina.isPending}
                          onClick={() => window.confirm(`Expirar ${m.nome}? Ela perde o acesso e a saída é desligada.`) && expirarMaquina.mutate(m.id)}
                        >
                          Expirar
                        </Button>
                        <Button size="sm" variant="danger" onClick={() => setAcao({ tipo: "remover", m })}>
                          Remover
                        </Button>
                      </div>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </Card>
        </>
      ) : null}

      {aba === "chaves" ? (
        <Card>
          <div style={{ ...linha, justifyContent: "space-between", alignItems: "center" }}>
            <p>Chaves para entrar na rede por linha de comando (uso avançado).</p>
            <Button onClick={() => setGerarChave(true)}>Gerar chave</Button>
          </div>
          {chaves.isError ? <p>{formatApiErrorMessage(chaves.error, t)}</p> : null}
          <table className="data-table">
            <thead>
              <tr>
                <th>Descrição</th>
                <th>Chave</th>
                <th>Tipo</th>
                <th>Situação</th>
                <th>Expira em</th>
                <th>Criada por</th>
                <th>Ações</th>
              </tr>
            </thead>
            <tbody>
              {(chaves.data ?? []).map((c) => (
                <tr key={c.id}>
                  <td>{c.descricao || c.node || "-"}</td>
                  <td>
                    <code>{c.prefixo}</code>
                  </td>
                  <td>{c.reutilizavel ? "reutilizável" : "uso único"}</td>
                  <td>
                    <Badge variant={c.status === "ativa" ? "success" : c.status === "usada" ? "info" : "muted"}>{c.status}</Badge>
                  </td>
                  <td>{data(c.expira_em)}</td>
                  <td>{c.criado_por || "-"}</td>
                  <td>
                    {c.status === "ativa" ? (
                      <Button
                        size="sm"
                        variant="danger"
                        disabled={revogar.isPending}
                        onClick={() => window.confirm("Revogar esta chave? Ninguém mais conseguirá usá-la.") && revogar.mutate(c.id)}
                      >
                        Revogar
                      </Button>
                    ) : (
                      "-"
                    )}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </Card>
      ) : null}

      {aba === "aprovar" ? <AprovarMaquina onDone={refresh} onError={erro} onOk={(m) => showToast("success", m)} /> : null}

      {aba === "historico" ? (
        <Card>
          {historico.isError ? <p>{formatApiErrorMessage(historico.error, t)}</p> : null}
          <table className="data-table">
            <thead>
              <tr>
                <th>Quando</th>
                <th>Quem</th>
                <th>Ação</th>
                <th>Máquina</th>
                <th>Motivo</th>
              </tr>
            </thead>
            <tbody>
              {(historico.data ?? []).map((h) => (
                <tr key={h.id}>
                  <td>{data(h.quando)}</td>
                  <td>{h.quem}</td>
                  <td>{ACOES[h.acao] ?? h.acao}</td>
                  <td>{h.maquina || "-"}</td>
                  <td>{h.motivo || "-"}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </Card>
      ) : null}

      {addNode ? (
        <AdicionarNode
          onClose={() => {
            setAddNode(false);
            refresh();
          }}
          onError={erro}
        />
      ) : null}
      {gerarChave ? (
        <GerarChave
          onClose={() => {
            setGerarChave(false);
            refresh();
          }}
          onError={erro}
          copiar={copiar}
        />
      ) : null}
      {acao ? (
        <AcaoMaquina
          acao={acao}
          onClose={() => setAcao(null)}
          onDone={() => {
            setAcao(null);
            refresh();
          }}
          onError={erro}
        />
      ) : null}
      <ToastContainer toasts={toasts} onDismiss={dismissToast} />
    </section>
  );
}

function AprovarMaquina({ onDone, onError, onOk }: { onDone: () => void; onError: (e: unknown) => void; onOk: (m: string) => void }) {
  const [codigo, setCodigo] = useState("");
  const [descricao, setDescricao] = useState("");
  const aprovar = useMutation({
    mutationFn: () => aprovarTailscaleMaquina({ chave_maquina: codigo, descricao }),
    onSuccess: () => {
      setCodigo("");
      setDescricao("");
      onOk("Máquina aprovada.");
      onDone();
    },
    onError,
  });
  return (
    <Card>
      <p>
        Na máquina nova rode <code>tailscale up --login-server=http://127.0.0.1:18080</code>. Ela mostra uma URL parecida com{" "}
        <code>.../register/CÓDIGO</code>. Cole a URL inteira (ou só o código) aqui.
      </p>
      <form
        style={{ ...coluna, maxWidth: 560 }}
        onSubmit={(e) => {
          e.preventDefault();
          aprovar.mutate();
        }}
      >
        <Campo rotulo="URL ou código da máquina">
          <Input value={codigo} onChange={(e) => setCodigo(e.target.value)} placeholder="https://.../register/..." required />
        </Campo>
        <Campo rotulo="Descrição">
          <Input value={descricao} onChange={(e) => setDescricao(e.target.value)} placeholder="Ex.: notebook da sala" />
        </Campo>
        <div>
          <Button type="submit" disabled={aprovar.isPending || !codigo.trim()}>
            Aprovar
          </Button>
        </div>
      </form>
    </Card>
  );
}

// Só para o texto de ajuda; o nome final (único) vem do servidor.
function slug(s: string) {
  return s.toLowerCase().replace(/[^a-z0-9]+/g, "-").replace(/^-+|-+$/g, "") || "node";
}

function AdicionarNode({ onClose, onError }: { onClose: () => void; onError: (e: unknown) => void }) {
  const [nome, setNome] = useState("node");
  const [horas, setHoras] = useState(24);
  const [so, setSo] = useState<SistemaOperacional>("linux");
  const [feito, setFeito] = useState<{ id: string; nome: string; so: SistemaOperacional } | null>(null);
  const gerar = useMutation({
    mutationFn: async () => {
      const i = await criarTailscaleInstalador({ nome, validade_horas: horas });
      await baixarTailscaleInstalador(i.id, so);
      return { id: i.id, nome: i.nome, so };
    },
    onSuccess: setFeito,
    onError,
  });
  const como = (s: SistemaOperacional, n: string) => (SISTEMAS.find((x) => x.key === s)?.como ?? "").replace("NOME", n);
  return (
    <Modal titulo="Adicionar node" onClose={onClose}>
      {feito ? (
        <>
          <p>
            Instalador de <strong>{feito.nome}</strong> baixado. A chave está dentro do arquivo e só funciona uma vez.
          </p>
          <p>{como(feito.so, feito.nome)}</p>
          <p>O andamento aparece na aba Máquinas: aguardando instalação, conectado, saída no ar.</p>
          <div style={linha}>
            <Button variant="secondary" onClick={() => baixarTailscaleInstalador(feito.id, feito.so).catch(onError)}>
              <Download size={14} /> Baixar de novo
            </Button>
            <Button onClick={onClose}>Fechar</Button>
          </div>
        </>
      ) : (
        <form
          style={coluna}
          onSubmit={(e) => {
            e.preventDefault();
            gerar.mutate();
          }}
        >
          <Campo rotulo="Nome do node">
            <Input value={nome} onChange={(e) => setNome(e.target.value)} placeholder="node" maxLength={60} />
          </Campo>
          <Campo rotulo="Validade do instalador (horas)">
            <Input type="number" min={1} max={720} value={horas} onChange={(e) => setHoras(Number(e.target.value) || 24)} />
          </Campo>
          <div>
            <span>Sistema do computador</span>
            <div className="segmented-control platform-detail-tabs" role="tablist" aria-label="Sistema operacional">
              {SISTEMAS.map((s) => (
                <button
                  key={s.key}
                  type="button"
                  role="tab"
                  aria-selected={so === s.key}
                  className="segmented-control-option platform-detail-tab"
                  onClick={() => setSo(s.key)}
                >
                  <span>{s.label}</span>
                </button>
              ))}
            </div>
            <p>{como(so, slug(nome))}</p>
          </div>
          <div>
            <Button type="submit" disabled={gerar.isPending}>
              <Download size={14} /> Baixar instalador
            </Button>
          </div>
        </form>
      )}
    </Modal>
  );
}

function GerarChave({ onClose, onError, copiar }: { onClose: () => void; onError: (e: unknown) => void; copiar: (t: string) => void }) {
  const [descricao, setDescricao] = useState("");
  const [reutilizavel, setReutilizavel] = useState(false);
  const [horas, setHoras] = useState(24);
  const [res, setRes] = useState<CriarChaveResp | null>(null);
  const criar = useMutation({
    mutationFn: () => criarTailscaleChave({ descricao, reutilizavel, validade_horas: horas }),
    onSuccess: setRes,
    onError,
  });
  return (
    <Modal titulo="Gerar chave de convite" onClose={onClose}>
      {res ? (
        <>
          <p>
            <strong>Esta chave só aparece agora.</strong> Copie antes de fechar.
          </p>
          <Campo rotulo="Chave">
            <div style={linha}>
              <code style={{ wordBreak: "break-all" }}>{res.chave}</code>
              <Button size="sm" variant="secondary" onClick={() => copiar(res.chave)}>
                <Copy size={14} /> Copiar
              </Button>
            </div>
          </Campo>
          <Campo rotulo="Comando de instalação (Linux)">
            <div style={linha}>
              <code style={{ wordBreak: "break-all" }}>{res.comando}</code>
              <Button size="sm" variant="secondary" onClick={() => copiar(res.comando)}>
                <Copy size={14} /> Copiar
              </Button>
            </div>
          </Campo>
          <div>
            <Button onClick={onClose}>Fechar</Button>
          </div>
        </>
      ) : (
        <form
          style={coluna}
          onSubmit={(e) => {
            e.preventDefault();
            criar.mutate();
          }}
        >
          <Campo rotulo="Descrição">
            <Input value={descricao} onChange={(e) => setDescricao(e.target.value)} placeholder="Ex.: casa da Ana" />
          </Campo>
          <label style={linha}>
            <input type="checkbox" checked={reutilizavel} onChange={(e) => setReutilizavel(e.target.checked)} />
            <span>Reutilizável (vale para várias máquinas)</span>
          </label>
          <Campo rotulo="Validade (horas, de 1 a 720)">
            <Input type="number" min={1} max={720} value={horas} onChange={(e) => setHoras(Number(e.target.value) || 24)} />
          </Campo>
          <div>
            <Button type="submit" disabled={criar.isPending}>
              Gerar chave
            </Button>
          </div>
        </form>
      )}
    </Modal>
  );
}

function AcaoMaquina({
  acao,
  onClose,
  onDone,
  onError,
}: {
  acao: { tipo: "renomear" | "remover"; m: TailscaleMachine };
  onClose: () => void;
  onDone: () => void;
  onError: (e: unknown) => void;
}) {
  const renomear = acao.tipo === "renomear";
  const [texto, setTexto] = useState(renomear ? acao.m.nome : "");
  const rodar = useMutation({
    mutationFn: () => (renomear ? renomearTailscaleMaquina(acao.m.id, texto.trim()) : removerTailscaleMaquina(acao.m.id, texto.trim())),
    onSuccess: onDone,
    onError,
  });
  return (
    <Modal titulo={renomear ? `Renomear ${acao.m.nome}` : `Remover ${acao.m.nome}`} onClose={onClose}>
      <form
        style={coluna}
        onSubmit={(e) => {
          e.preventDefault();
          rodar.mutate();
        }}
      >
        {!renomear ? <p>A máquina sai da rede e a saída residencial dela é desligada. Informe o motivo.</p> : null}
        <Campo rotulo={renomear ? "Novo nome (letras minúsculas, números e hífen)" : "Motivo"}>
          <Input value={texto} onChange={(e) => setTexto(e.target.value)} required autoFocus />
        </Campo>
        <div>
          <Button type="submit" variant={renomear ? "primary" : "danger"} disabled={rodar.isPending || !texto.trim()}>
            {renomear ? "Renomear" : "Remover"}
          </Button>
        </div>
      </form>
    </Modal>
  );
}
