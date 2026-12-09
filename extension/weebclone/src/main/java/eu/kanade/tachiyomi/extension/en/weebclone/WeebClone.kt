package eu.kanade.tachiyomi.extension.en.weebclone

import eu.kanade.tachiyomi.network.GET
import eu.kanade.tachiyomi.source.model.Filter
import eu.kanade.tachiyomi.source.model.FilterList
import eu.kanade.tachiyomi.source.model.MangasPage
import eu.kanade.tachiyomi.source.model.Page
import eu.kanade.tachiyomi.source.model.SChapter
import eu.kanade.tachiyomi.source.model.SManga
import eu.kanade.tachiyomi.source.online.HttpSource
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.Json
import okhttp3.HttpUrl.Companion.toHttpUrl
import okhttp3.Request
import okhttp3.Response
import rx.Observable
import java.net.URLEncoder

/**
 * WeebClone — Mihon/Tachiyomi source backed by a self-hosted Weeb Central
 * mirror API. All traffic (API, covers, pages) stays on [baseUrl]; upstream
 * CDN hosts are never contacted directly, which keeps it working on
 * networks that block manga sites/CDNs outright.
 */
class WeebClone : HttpSource() {

    override val name = "WeebClone"

    override val baseUrl = BuildConfig.API_BASE_URL

    override val lang = "en"

    override val id = 8234567890123456789L

    override val supportsLatest = true

    private val json = Json { ignoreUnknownKeys = true }

    /**
     * Route an upstream image URL through our /img proxy so the reader
     * never touches upstream CDN hosts directly.
     */
    private fun proxied(raw: String, w: Int): String =
        "$baseUrl/img?u=${URLEncoder.encode(raw, "UTF-8")}&w=$w"

    // ============================== Popular ==============================

    override fun popularMangaRequest(page: Int): Request {
        // 1:1 with the website's Browse sorted by Popularity: the backend
        // fans out over several sorts and returns the merged, de-duplicated
        // set (~124 items). /api/hot is only a tiny top-10 list.
        return GET("$baseUrl/api/browse?sort=Popularity&order=Descending", headers)
    }

    override fun popularMangaParse(response: Response): MangasPage =
        searchMangaParse(response)

    /**
     * Normalize a title for display: trim, collapse whitespace, unify
     * dashes/quotes, and apply title casing when upstream ships an
     * all-lowercase title (looks unprofessional otherwise). Mixed-case
     * titles are left untouched — assume intentional stylization.
     */
    private fun String.normalizedTitle(): String {
        var t = trim()
            .replace(Regex("\\s+"), " ")
            .replace(Regex("[—–―]"), "-")
            .replace(Regex("[‘’`´]"), "'")
            .replace(Regex("[“”]"), "\"")
        if (t.any { it.isLetter() } && t.none { it.isUpperCase() }) {
            t = t.split(" ").joinToString(" ") { word ->
                word.replaceFirstChar { it.uppercase() }
            }
        }
        return t
    }

    // =============================== Latest ===============================

    override fun latestUpdatesRequest(page: Int): Request =
        GET("$baseUrl/api/latest/$page", headers)

    override fun latestUpdatesParse(response: Response): MangasPage {
        val items = json.decodeFromString<List<LatestDto>>(response.body!!.string())
        val mangas = items.map { dto ->
            SManga.create().apply {
                url = "/api/series/${dto.series_id}"
                title = dto.series_title.normalizedTitle()
                thumbnail_url = proxied(dto.cover, 600)
            }
        }
        return MangasPage(mangas, hasNextPage = items.isNotEmpty())
    }

    // =============================== Search ===============================

    override fun searchMangaRequest(page: Int, query: String, filters: FilterList): Request {
        val url = "$baseUrl/api/browse".toHttpUrl().newBuilder().apply {
            if (query.isNotBlank()) addQueryParameter("text", query)
            var sortSet = false
            var orderSet = false
            filters.forEach { filter ->
                when (filter) {
                    is SortFilter -> {
                        addQueryParameter("sort", filter.values[filter.state])
                        sortSet = true
                    }
                    is OrderFilter -> {
                        addQueryParameter("order", filter.values[filter.state])
                        orderSet = true
                    }
                    is StatusFilter -> {
                        filter.state.forEach { cb ->
                            if (cb.state) addQueryParameter("status", cb.name)
                        }
                    }
                    is TypeFilter -> {
                        filter.state.forEach { cb ->
                            if (cb.state) addQueryParameter("type", cb.name)
                        }
                    }
                    is IncludeGenresFilter -> {
                        filter.state.forEach { cb ->
                            if (cb.state) addQueryParameter("tag", cb.name)
                        }
                    }
                    is ExcludeGenresFilter -> {
                        filter.state.forEach { cb ->
                            if (cb.state) addQueryParameter("extag", cb.name)
                        }
                    }
                    is OfficialFilter -> {
                        filter.values[filter.state].takeIf { it != "Any" }
                            ?.let { addQueryParameter("official", it) }
                    }
                    is AnimeFilter -> {
                        filter.values[filter.state].takeIf { it != "Any" }
                            ?.let { addQueryParameter("anime", it) }
                    }
                    is AdultFilter -> {
                        filter.values[filter.state].takeIf { it != "Any" }
                            ?.let { addQueryParameter("adult", it) }
                    }
                    else -> Unit
                }
            }
            if (!sortSet) addQueryParameter("sort", "Best Match")
            if (!orderSet) addQueryParameter("order", "Descending")
        }.build()
        return GET(url, headers)
    }

    override fun searchMangaParse(response: Response): MangasPage {
        // The backend fans out over several sorts and returns the merged,
        // de-duplicated set on page 1 (~124 items).
        val items = json.decodeFromString<List<BrowseDto>>(response.body!!.string())
        val mangas = items.map { dto ->
            SManga.create().apply {
                url = "/api/series/${dto.id}"
                title = dto.title.normalizedTitle()
                thumbnail_url = proxied(dto.cover, 600)
                genre = dto.tags.joinToString(", ")
                status = dto.status.toStatus()
            }
        }
        return MangasPage(mangas, hasNextPage = false)
    }

    override fun getFilterList(): FilterList = FilterList(
        Filter.Header("Browse the self-hosted mirror catalog"),
        SortFilter(),
        OrderFilter(),
        StatusFilter(),
        TypeFilter(),
        IncludeGenresFilter(),
        ExcludeGenresFilter(),
        OfficialFilter(),
        AnimeFilter(),
        AdultFilter(),
    )

    private class SortFilter : Filter.Select<String>(
        "Sort by",
        arrayOf("Best Match", "Alphabet", "Popularity", "Subscribers", "Recently Added", "Latest Updates"),
    )

    private class OrderFilter : Filter.Select<String>(
        "Order",
        arrayOf("Descending", "Ascending"),
    )

    private class StatusFilter : Filter.Group<Filter.CheckBox>(
        "Status",
        listOf("Ongoing", "Complete", "Hiatus", "Cancelled").map { CheckBoxVal(it) },
    )

    private class TypeFilter : Filter.Group<Filter.CheckBox>(
        "Type",
        listOf("Manga", "Manhwa", "Manhua", "OEL").map { CheckBoxVal(it) },
    )

    private class IncludeGenresFilter : Filter.Group<Filter.CheckBox>(
        "Include genres",
        GENRES.map { CheckBoxVal(it) },
    )

    private class ExcludeGenresFilter : Filter.Group<Filter.CheckBox>(
        "Exclude genres",
        GENRES.map { CheckBoxVal(it) },
    )

    private class CheckBoxVal(name: String) : Filter.CheckBox(name)

    private class OfficialFilter : Filter.Select<String>(
        "Official",
        arrayOf("Any", "Yes", "No"),
    )

    private class AnimeFilter : Filter.Select<String>(
        "Anime",
        arrayOf("Any", "Yes", "No"),
    )

    private class AdultFilter : Filter.Select<String>(
        "Adult",
        arrayOf("Any", "Yes", "No"),
    )

    // =========================== Manga details ===========================

    // mangaDetailsRequest default (baseUrl + manga.url) is correct:
    // GET /api/series/{id}

    override fun mangaDetailsParse(response: Response): SManga {
        val dto = json.decodeFromString<SeriesDto>(response.body!!.string())
        return SManga.create().apply {
            title = dto.title.normalizedTitle()
            thumbnail_url = proxied(dto.cover, 600)
            author = dto.author
            artist = dto.author
            description = dto.description
            genre = dto.tags.joinToString(", ")
        }
    }

    // ============================== Chapters ==============================

    // The series endpoint pages its chapter list server-side
    // (?offset= / ?limit=, max 500 per page, chapter_total gives the
    // full count), so the default single-request chapter fetch would
    // silently truncate any series longer than one page. Fetch every
    // page and concatenate instead.

    override fun fetchChapterList(manga: SManga): Observable<List<SChapter>> =
        Observable.fromCallable {
            val id = manga.url.substringAfterLast("/").substringBefore("?")
            val refs = mutableListOf<ChapterRefDto>()
            var total = Int.MAX_VALUE
            var offset = 0
            while (offset < total) {
                val request = GET("$baseUrl/api/series/$id?offset=$offset&limit=500", headers)
                val dto = client.newCall(request).execute().use { response ->
                    json.decodeFromString<SeriesDto>(response.body!!.string())
                }
                if (dto.chapter_total > 0) total = dto.chapter_total
                if (dto.chapters.isEmpty()) break
                refs += dto.chapters
                offset += dto.chapters.size
                // No total reported: a single page is all there is.
                if (dto.chapter_total == 0) break
            }
            refs.map { it.toSChapter() }
        }

    override fun chapterListParse(response: Response): List<SChapter> {
        val dto = json.decodeFromString<SeriesDto>(response.body!!.string())
        return dto.chapters.map { it.toSChapter() }
    }

    private fun ChapterRefDto.toSChapter(): SChapter =
        SChapter.create().apply {
            url = "/api/chapter/$id"
            name = label
            chapter_number = CHAPTER_NUMBER_REGEX.find(label)
                ?.groupValues?.get(1)?.toFloatOrNull() ?: 0f
            // The API does not expose upload dates.
            date_upload = 0L
        }

    // ================================ Pages ================================

    // pageListRequest default (baseUrl + chapter.url) is correct:
    // GET /api/chapter/{id}

    override fun pageListParse(response: Response): List<Page> {
        val dto = json.decodeFromString<ChapterDto>(response.body!!.string())
        return dto.pages.mapIndexed { index, raw ->
            // pages[] are raw upstream CDN URLs — proxy them.
            Page(index, imageUrl = proxied(raw, 1200))
        }
    }

    // Pages already carry their final (proxied) image URL.
    override fun fetchImageUrl(page: Page): Observable<String> =
        Observable.just(page.imageUrl)

    override fun imageUrlParse(response: Response): String =
        response.request.url.toString()

    // ============================ Deep-link URLs ============================

    // The frontend is an SPA with hash routes.
    override fun getMangaUrl(manga: SManga): String =
        "$baseUrl/#/series/${manga.url.substringAfterLast("/").substringBefore("?")}"

    override fun getChapterUrl(chapter: SChapter): String =
        "$baseUrl/#/chapter/${chapter.url.substringAfterLast("/").substringBefore("?")}"

    // ================================ DTOs =================================

    @Serializable
    private data class LatestDto(
        val series_id: String,
        val series_title: String,
        val cover: String,
        val chapter_id: String = "",
    )

    @Serializable
    private data class BrowseDto(
        val id: String,
        val title: String,
        val cover: String,
        val kind: String = "",
        val status: String = "",
        val tags: List<String> = emptyList(),
    )

    @Serializable
    private data class SeriesDto(
        val id: String,
        val title: String,
        val cover: String,
        val description: String = "",
        val author: String = "",
        // Note: /api/series has no status field (the website doesn't show
        // one on the detail page either) — status stays UNKNOWN here.
        val tags: List<String> = emptyList(),
        val chapters: List<ChapterRefDto> = emptyList(),
        val chapter_total: Int = 0,
    )

    @Serializable
    private data class ChapterRefDto(
        val id: String,
        val label: String,
    )

    @Serializable
    private data class ChapterDto(
        val id: String,
        val pages: List<String> = emptyList(),
    )

    private fun String.toStatus(): Int = when (lowercase()) {
        "ongoing" -> SManga.ONGOING
        "complete" -> SManga.COMPLETED
        "hiatus" -> SManga.ON_HIATUS
        "cancelled", "canceled" -> SManga.CANCELLED
        else -> SManga.UNKNOWN
    }

    companion object {
        private val CHAPTER_NUMBER_REGEX = Regex("""(\d+(?:\.\d+)?)""")

        // Same 32 genres as the website's Browse page (/api/genres).
        private val GENRES = listOf(
            "Action", "Adult", "Adventure", "Comedy", "Doujinshi", "Drama",
            "Ecchi", "Fantasy", "Harem", "Hentai", "Historical", "Horror",
            "Isekai", "Josei", "Lolicon", "Mature", "Mecha", "Mystery",
            "Other", "Psychological", "Romance", "Sci-fi", "Seinen",
            "Shotacon", "Shoujo", "Shounen", "Smut", "Sports", "Supernatural",
            "Tragedy", "Yaoi", "Yuri",
        )
    }
}
