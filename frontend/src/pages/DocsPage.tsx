import { useEffect, useState, type ReactNode } from 'react'
import { Link } from 'react-router-dom'
import { useStore } from '../store'

// Коротка довідка по сервісу: що де, як працює, що налаштувати. Текст свідомо стислий —
// подробиці для розробника лежать у README.md.

const SECTIONS: { id: string; title: string }[] = [
  { id: 'flow', title: 'Як усе працює' },
  { id: 'start', title: 'Що підготувати' },
  { id: 'sources', title: 'Джерела й парсери' },
  { id: 'filter', title: 'Фільтр' },
  { id: 'feed', title: 'Стрічка й вкладка вакансії' },
  { id: 'board', title: 'Дошка й стадії' },
  { id: 'cv', title: 'CV для агента' },
  { id: 'tailor', title: 'Адаптоване CV і лист' },
  { id: 'prompts', title: 'Промпти' },
  { id: 'company', title: 'Оцінка компанії' },
  { id: 'dupes', title: 'Дублі вакансій' },
  { id: 'data', title: 'Налаштування й дані' },
]

function Sec({ id, title, children }: { id: string; title: string; children: ReactNode }) {
  return (
    <section id={id} className="panel docs-sec">
      <h2>{title}</h2>
      {children}
    </section>
  )
}

export default function DocsPage() {
  const { meta } = useStore()
  const batch = meta?.tailor_batch || 15
  const [active, setActive] = useState('flow')

  // Підсвічуємо в змісті розділ, який зараз на екрані.
  useEffect(() => {
    const obs = new IntersectionObserver((entries) => {
      const vis = entries.filter((e) => e.isIntersecting).sort((a, b) => a.boundingClientRect.top - b.boundingClientRect.top)
      if (vis[0]) setActive(vis[0].target.id)
    }, { rootMargin: '-90px 0px -60% 0px' })
    SECTIONS.forEach((s) => { const el = document.getElementById(s.id); if (el) obs.observe(el) })
    return () => obs.disconnect()
  }, [])

  const jump = (id: string) => {
    const el = document.getElementById(id)
    setActive(id)
    if (el) window.scrollTo({ top: el.getBoundingClientRect().top + window.scrollY - 88, behavior: 'smooth' })
  }

  return (
    <div className="page docs">
      <nav className="docs-toc">
        <div className="side-h">Документація</div>
        {SECTIONS.map((s) => (
          <button key={s.id} className={active === s.id ? 'on' : ''} onClick={() => jump(s.id)}>{s.title}</button>
        ))}
      </nav>

      <div className="docs-body">
        <Sec id="flow" title="Як усе працює">
          <p>Сервіс сам збирає вакансії, відсіює зайве твоїм фільтром і веде кожен відгук до оферу. Шлях вакансії:</p>
          <ol className="docs-flow">
            <li><b>Парсери</b><span>кожні 4 год збирають вакансії з 7 сайтів</span></li>
            <li><b>Фільтр</b><span>лишає твою спеціалізацію, рівень, стек і локацію</span></li>
            <li><b>Стрічка</b><span>гортаєш нові по одній і вирішуєш</span></li>
            <li><b>Буду подаватися</b><span>збираєш ті, що сподобались</span></li>
            <li><b>Агент</b><span>пише CV і лист під кожну пачкою</span></li>
            <li><b>Відгук</b><span>подаєшся на сайті й фіксуєш, що надіслав</span></li>
            <li><b>Дошка</b><span>ведеш до співбесіди й оферу</span></li>
          </ol>
        </Sec>

        <Sec id="start" title="Що підготувати">
          <ul className="docs-list">
            <li><b>CV.</b> Завантаж PDF або DOCX у <Link to="/documents">«Мої CV»</Link> і натисни «Заповнити з тексту CV»: форма заповниться сама. Перевір її, особливо рівні мов, і збережи. Саме з цієї форми агент бере факти.</li>
            <li><b>Шаблон супровідного листа.</b> Там же, «Шаблони супровідних листів». Агент бере перший як зразок стилю. Без шаблону лист теж буде, але загальніший.</li>
            <li><b>Ключ Gemini.</b> <Link to="/settings">«Налаштування»</Link> → «Ключі API і моделі». Безкоштовний ключ: aistudio.google.com/apikey. Без ключа все працює, крім агента й оцінки компаній.</li>
            <li><b>Фільтр.</b> Іконка фільтра в шапці: спеціалізація, рівень, стек, формат і місто.</li>
          </ul>
        </Sec>

        <Sec id="sources" title="Джерела й парсери">
          <p>Сайти вмикаються перемикачами на сторінці <Link to="/parsers">«Парсери»</Link>, там же «Запустити зараз» і «Запустити лише це».</p>
          <table className="tbl docs-tbl">
            <tbody>
              <tr><td><span className="src dou">DOU</span> <span className="src djinni">Djinni</span></td><td>Україна. Беруть твої спеціалізації й рівні з фільтра.</td></tr>
              <tr><td><span className="src careers">Сайт компанії</span></td><td>Кар'єрні сторінки обраних компаній (Preply, Solidgate, GitLab…), подача напряму.</td></tr>
              <tr><td><span className="src nofluffjobs">No Fluff Jobs</span> <span className="src justjoin">Just Join IT</span></td><td>Польща / ЄС, часто з вилкою зарплати.</td></tr>
              <tr><td><span className="src arbeitnow">Arbeitnow</span> <span className="src himalayas">Himalayas</span></td><td>Німеччина / ЄС і remote, де можна працювати з України.</td></tr>
            </tbody>
          </table>
          <p className="muted small">Із закордонних сайтів беруться лише віддалені вакансії. Знайдена повторно вакансія оновлює тільки опис: твоя стадія, нотатки й CV не змінюються.</p>
        </Sec>

        <Sec id="filter" title="Фільтр">
          <p>Вакансія потрапляє в стрічку «Нові», лише якщо проходить усі умови:</p>
          <ul className="docs-list">
            <li><b>Спеціалізація й рівень.</b> Trainee вважається Junior, Lead — Senior. Ці дві умови парсери застосовують ще на сайті.</li>
            <li><b>Технології.</b> Достатньо однієї з обраних у назві, навичках чи описі.</li>
            <li><b>Виключні слова.</b> Слово в назві ховає вакансію (наприклад, «PHP»).</li>
            <li><b>Формат і місто.</b> Офіс — у твоїх містах; віддалено — з дозволених країн (Ukraine, EU, Worldwide…). Якщо формат невідомий, вакансія проходить.</li>
          </ul>
          <p className="muted small">Роки досвіду фільтр не рахує. Усі вакансії, зокрема поза фільтром, видно в <Link to="/vacancies">«Усіх вакансіях»</Link>.</p>
        </Sec>

        <Sec id="feed" title="Стрічка й вкладка вакансії">
          <ul className="docs-list">
            <li><b>Рішення по кожній:</b> «Відгукнутися», «Буду подаватися», «Не цікаво» або ☆ зберегти. Стрілки ← → гортають.</li>
            <li><b>Вкладка вакансії.</b> «Відгукнутися» відкриває сайт в одній вкладці, якою керує сервіс. Поставив стадію — вона закривається сама. Закрив її сам без рішення — сервіс спитає, що ти там зробив. Cmd+клік відкриває звичайне посилання.</li>
            <li><b>«Так, я подався»</b> питає, яке CV і лист надіслав, контакт рекрутера і коли нагадати про фолоу-ап.</li>
            <li><b>Плашка ➤ у шапці</b> — скільки вакансій у «Буду подаватися» і скільки з них ще без CV відносно пачки з {batch}.</li>
          </ul>
        </Sec>

        <Sec id="board" title="Дошка й стадії">
          <div className="docs-stages">
            {['Буду подаватися', 'Відгуки', 'Фолоу-апи', 'Тестові', 'Співбесіди', 'Офери'].map((s) => <span key={s} className="pill">{s}</span>)}
            <span className="muted small">+ Відмови, Архів</span>
          </div>
          <p>Картки перетягуються між колонками. Ліворуч — план на день (відгуки й фолоу-апи), прогрес по стадіях і задачі. Зелена смужка на картці — CV вже адаптоване. <Link to="/table">«Таблиця»</Link> показує ті самі відгуки рядками з експортом у CSV.</p>
        </Sec>

        <Sec id="cv" title="CV для агента">
          <p>Форма в <Link to="/documents">«Мої CV»</Link> — єдине джерело фактів для агента: контакти, summary, досвід, навички, мови з рівнями, освіта. З неї збирається текст, який агент отримує з кожним запитом («Текст для агента» показує його).</p>
          <p className="muted small">Агент нічого не додає від себе: роки, посади, дати й рівні мов беруться лише звідси. Хочеш інше в CV — виправ форму.</p>
        </Sec>

        <Sec id="tailor" title="Адаптоване CV і лист">
          <ul className="docs-list">
            <li><b>Пачкою.</b> На дошці в колонці «Буду подаватися» познач вакансії (або «Усі без CV») → «Адаптувати». Агент пише CV і лист для {batch} вакансій <b>одним запитом</b>, тож найвигідніше набирати кількість, кратну {batch}.</li>
            <li><b>По одній.</b> «Адаптувати під цю вакансію» в стрічці чи картці — стає в ту саму чергу.</li>
            <li><b>Що робить агент:</b> переставляє акценти, вживає ключові слова вакансії там, де вони правдиві, і пише лист на 120–180 слів. Завжди англійською.</li>
            <li><b>Черга</b> — кнопка «Агент» у шапці: що пишеться, що впало (можна повторити). Повна історія — на сторінці <Link to="/agent">історії агента</Link>.</li>
            <li><b>Результат</b> — документи вакансії: їх можна відредагувати, скопіювати чи зберегти в PDF.</li>
          </ul>
          <p className="muted small">Ланцюжок моделей: основна для CV → запасні Gemini → Claude, якщо є ключ. Модель, що написала CV, видно в назві документа.</p>
        </Sec>

        <Sec id="prompts" title="Промпти">
          <p>Усе, що сервіс надсилає моделі, редагується в <Link to="/settings">«Налаштуваннях»</Link> → «Промпти агента». Зміни діють з наступного запиту.</p>
          <table className="tbl docs-tbl">
            <tbody>
              <tr><td>Агент CV: інструкції</td><td>головні правила: не вигадувати, англійською, як писати лист</td></tr>
              <tr><td>Запит для однієї / пакетний</td><td>як подаються CV і вакансії; <code>{'{{змінні}}'}</code> підставляє сервіс</td></tr>
              <tr><td>Структура CV</td><td>розділи CV, з яких будується PDF</td></tr>
              <tr><td>Форма CV: розбір тексту</td><td>як заповнити форму з завантаженого CV</td></tr>
              <tr><td>Оцінка компанії</td><td>як оцінювати роботодавця за відгуками</td></tr>
            </tbody>
          </table>
          <p className="muted small">Вимогу «лише англійською» сервіс додає до кожного запиту сам — її не прибрати редагуванням.</p>
        </Sec>

        <Sec id="company" title="Оцінка компанії">
          <p>Для вакансій з DOU агент читає відгуки про роботодавця і ставить оцінку 0–10 з плюсами, мінусами й червоними прапорцями. Нові компанії оцінюються автоматично після парсингу, пачками й окремою дешевою моделлю, щоб не витрачати ліміт на CV. Оцінку видно в стрічці й у «Усіх вакансіях».</p>
        </Sec>

        <Sec id="dupes" title="Дублі вакансій">
          <p>Та сама вакансія (компанія + назва за 60 днів) з іншого сайту чи іншого міста не створюється вдруге: вона дописується до наявної. Картка одна, а в ній видно всі сайти з посиланнями, тож можна обрати найкращий канал — і не податися двічі.</p>
        </Sec>

        <Sec id="data" title="Налаштування й дані">
          <ul className="docs-list">
            <li><b>Ключі й моделі</b> — у базі, правляться в «Налаштуваннях». Інтерфейс показує лише останні 4 символи ключа.</li>
            <li><b>Усе твоє лежить локально</b> в папці <code>data/</code>: база, завантажені CV, резервні копії. Вона в .gitignore і нікуди не відправляється.</li>
            <li><b>Назовні йде</b> лише те, що потрібно моделі (Gemini чи Claude): текст CV і вакансій, коли агент пише CV, і публічні відгуки про компанію для оцінки.</li>
            <li><b>Ціль на день</b> (відгуки, фолоу-апи) задається на сторінці «Парсери».</li>
          </ul>
        </Sec>
      </div>
    </div>
  )
}
